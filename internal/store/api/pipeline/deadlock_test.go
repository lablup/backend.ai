package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

const deadlockState = "40P01"

// deadlockEnv is the environment of h with a short wait between the runs.
func deadlockEnv(h *harness) pipeline.Env {
	env := h.env
	env.Deadlock = pipeline.DeadlockOptions{Attempts: 3, MaxDelay: time.Millisecond}
	return env
}

func deadlock() error { return &pgconn.PgError{Code: deadlockState} }

// rerun is a body that writes a new value in each run and ends the first runs with an error.
type rerun struct {
	body bodyFn[string]
	// runs is the number of runs of body, and last the value of the last one.
	runs int
	last string
}

// failFirst is a rerun whose first n runs end with err.
func failFirst(n int, err error) *rerun {
	r := &rerun{}
	r.body = func(ctx context.Context, tx pgx.Tx) (string, error) {
		r.runs++
		r.last = newV7String()
		if _, werr := write(r.last, false)(ctx, tx); werr != nil {
			return "", werr
		}
		if r.runs <= n {
			return "", err
		}
		return r.last, nil
	}
	return r
}

func globalWriter(body bodyFn[string]) targetedWriter[string] {
	return targetedWriter[string]{
		testWriter: testWriter[string]{req: globalReq(), body: body},
		targets:    func(v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} },
	}
}

func TestAWriteThatDeadlockedRunsAgainAndRecordsItsLastRun(t *testing.T) {
	h := newHarness(t)
	r := failFirst(2, deadlock())
	got, err := pipeline.Write(ctxOf(rbac.Superadmin), deadlockEnv(h), globalWriter(r.body))
	if err != nil || r.runs != 3 || got != r.last {
		t.Fatalf("got %q, %v after %d runs, want %q", got, err, r.runs, r.last)
	}
	wantWrites(t, h, r.last)
	wantResults(t, h, audit.Succeeded)
	wantTargets(t, h.rec.entries[0], domainRuntime(r.last))
	wantRow(t, wantLogCount(t, h, 1)[0], "global", "success")
}

func TestAWriteThatAlwaysDeadlocksEndsAsOneRunDoes(t *testing.T) {
	h := newHarness(t)
	r := failFirst(3, deadlock())
	_, err := pipeline.Write(ctxOf(rbac.Superadmin), deadlockEnv(h), globalWriter(r.body))
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != deadlockState || r.runs != 3 {
		t.Fatalf("got %v after %d runs, want the deadlock after 3", err, r.runs)
	}
	wantWrites(t, h)
	wantResults(t, h, audit.Failed)
	wantRow(t, wantLogCount(t, h, 1)[0], "global", "error")
}

func TestAWriteThatEndsInAnotherErrorRunsOnce(t *testing.T) {
	tdb := newTestDB(t)
	for name, tc := range map[string]struct {
		err  error
		role rbac.SystemRole
		runs int
	}{
		"conflict":      {err: errcode.NewEntity("domain", errcode.Update, errcode.Conflict), role: rbac.Superadmin, runs: 1},
		"invalid input": {err: errcode.NewEntity("domain", errcode.Update, errcode.InvalidInput), role: rbac.Superadmin, runs: 1},
		"serialization": {err: &pgconn.PgError{Code: "40001"}, role: rbac.Superadmin, runs: 1},
		"refused":       {err: ErrBody, role: rbac.User, runs: 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := tdb.harness(t)
			r := failFirst(3, tc.err)
			if _, err := pipeline.Write(ctxOf(tc.role), deadlockEnv(h), globalWriter(r.body)); err == nil {
				t.Fatal("got no error")
			}
			if r.runs != tc.runs || len(h.rec.entries) != 1 {
				t.Fatalf("runs = %d, entries = %d", r.runs, len(h.rec.entries))
			}
		})
	}
}

// A deadlock of the commit comes after the audit entry of the run, which is rolled back with it.
func TestAWriteThatDeadlockedAtTheCommitRunsAgain(t *testing.T) {
	h := newHarness(t)
	for _, sql := range []string{
		`CREATE SEQUENCE commits`,
		`CREATE FUNCTION deadlock_once() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			IF nextval('commits') = 1 THEN RAISE EXCEPTION USING ERRCODE = '` + deadlockState + `'; END IF; RETURN NEW; END $$`,
		`CREATE CONSTRAINT TRIGGER deadlock_once AFTER INSERT ON probe DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION deadlock_once()`,
	} {
		if _, err := h.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	r := failFirst(0, nil)
	if _, err := pipeline.Write(ctxOf(rbac.Superadmin), deadlockEnv(h), globalWriter(r.body)); err != nil || r.runs != 2 {
		t.Fatalf("got %v after %d runs", err, r.runs)
	}
	wantWrites(t, h, r.last)
	wantTargets(t, h.rec.entries[len(h.rec.entries)-1], domainRuntime(r.last))
	wantRow(t, wantLogCount(t, h, 1)[0], "global", "success")
}

func TestAWriteWhoseContextEndsDoesNotRunAgain(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(ctxOf(rbac.Superadmin))
	defer cancel()
	// The request ends while the body runs.
	end := cancel
	runs := 0
	_, err := pipeline.Write(ctx, deadlockEnv(h), globalWriter(func(context.Context, pgx.Tx) (string, error) {
		runs++
		end()
		return "", deadlock()
	}))
	if err == nil || runs != 1 {
		t.Fatalf("got %v after %d runs", err, runs)
	}
}

func TestAWorkerWriteThatDeadlockedRunsAgain(t *testing.T) {
	h := newHarness(t)
	r := failFirst(1, deadlock())
	got, err := pipeline.WriteAsWorker(t.Context(), deadlockEnv(h), testWorker[string]{body: r.body})
	if err != nil || r.runs != 2 || got != r.last {
		t.Fatalf("got %q, %v after %d runs", got, err, r.runs)
	}
	wantWrites(t, h, r.last)
}

type testWorker[T any] struct{ body bodyFn[T] }

func (w testWorker[T]) Write(ctx context.Context, tx pgx.Tx) (T, error) { return w.body(ctx, tx) }

// bulkRerun is a bulk write and the number of times it ran.
type bulkRerun struct {
	w    testBulk[entity.DomainID, string]
	runs int
}

// deadlockBulk is a bulk write of a, b and c, in that order, where b deadlocks in the first
// failing runs and c fails in every run. It answers each item with the number of its run.
func deadlockBulk(failing int) *bulkRerun {
	ids := []entity.DomainID{newID(), newID(), newID()}
	r := &bulkRerun{}
	r.w = testBulk[entity.DomainID, string]{
		req:     bulkReq(rbac.BulkEntities),
		items:   ids,
		targets: domainTargets,
		apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (string, error) {
			switch {
			case id == ids[0]:
				r.runs++
			case id == ids[1] && r.runs <= failing:
				return "", deadlock()
			case id == ids[2]:
				return "", ErrBody
			}
			return fmt.Sprintf("%s/%d", id, r.runs), nil
		},
	}
	return r
}

func TestABulkWriteWithADeadlockedItemRunsAllItsItemsAgain(t *testing.T) {
	h := newHarness(t)
	r := deadlockBulk(1)
	ids := r.w.items
	res, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), deadlockEnv(h), r.w)
	if err != nil || r.runs != 2 {
		t.Fatalf("got %v after %d runs", err, r.runs)
	}
	want := []string{ids[0].String() + "/2", ids[1].String() + "/2"}
	if !slices.Equal(res.Successes, want) || len(res.Failed) != 1 || res.Failed[0].ID != ids[2] {
		t.Fatalf("got %+v", res)
	}
	wantLogCount(t, h, 3)
}

func TestABulkItemThatAlwaysDeadlocksFailsInTheLastRun(t *testing.T) {
	h := newHarness(t)
	r := deadlockBulk(3)
	ids := r.w.items
	res, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), deadlockEnv(h), r.w)
	if err != nil || r.runs != 3 {
		t.Fatalf("got %v after %d runs", err, r.runs)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 2 || res.Failed[0].ID != ids[1] {
		t.Fatalf("got %+v", res)
	}
	wantLogCount(t, h, 3)
}

// idOrderedBulk is an ownedBulk whose body locks no owner.
type idOrderedBulk struct{ ownedBulk }

func (idOrderedBulk) OrderByID() {}

// The field rows of an IDOrdered write run in the order of their ids.
func TestBulkOfFieldRowsOfAnIDOrderedWriterRunsInTheOrderOfTheIDs(t *testing.T) {
	h := newHarness(t)
	first, second := newID(), newID()
	a, b := newID(), newID()
	var ran []entity.DomainID
	_, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, idOrderedBulk{ownedBulk{
		testBulk: testBulk[entity.DomainID, entity.DomainID]{
			req:   bulkReq(rbac.BulkFieldOwners),
			items: []entity.DomainID{b, a},
			apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
				ran = append(ran, id)
				return id, nil
			},
		},
		owners: map[entity.DomainID]entity.DomainID{a: second, b: first},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ran, []entity.DomainID{a, b}) {
		t.Fatalf("the bodies ran for %v", ran)
	}
}
