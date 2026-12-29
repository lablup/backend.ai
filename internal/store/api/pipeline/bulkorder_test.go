package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// lockWaitLimit ends a test of concurrent writes whose interleaving does not come about.
const lockWaitLimit = 30 * time.Second

type bulkAnswer struct {
	res query.Partial[entity.DomainID, entity.DomainID]
	err error
}

// Two bulk writes name the same rows in opposite orders. The first holds the lock of its first
// item until the second waits on a lock, so the interleaving is the same in every run.
func TestBulkWritesInOppositeOrdersDoNotDeadlock(t *testing.T) {
	h := newHarness(t)
	env := h.env
	env.Audit = newRecorder(t)
	x, y := newID(), newID()
	for _, id := range []entity.DomainID{x, y} {
		if _, err := h.pool.Exec(t.Context(), `INSERT INTO probe (v) VALUES ($1)`, id.String()); err != nil {
			t.Fatal(err)
		}
	}
	limit, cancel := context.WithTimeout(t.Context(), lockWaitLimit)
	defer cancel()
	actor, cancelActor := context.WithTimeout(ctxOf(rbac.Superadmin), lockWaitLimit)
	defer cancelActor()
	lockRow := func(ctx context.Context, tx pgx.Tx, id entity.DomainID) error {
		_, err := tx.Exec(ctx, `UPDATE probe SET v = v WHERE v = $1`, id.String())
		return err
	}
	// start runs a bulk write of items. around runs the lock of each item.
	start := func(items []entity.DomainID, around func(context.Context, pgx.Tx, func() error) error) <-chan bulkAnswer {
		done := make(chan bulkAnswer, 1)
		go func() {
			res, err := pipeline.WriteBulk(actor, env, testBulk[entity.DomainID, entity.DomainID]{
				req:     bulkReq(rbac.BulkEntities),
				items:   items,
				targets: domainTargets,
				apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
					return id, around(ctx, tx, func() error { return lockRow(ctx, tx, id) })
				},
			})
			done <- bulkAnswer{res: res, err: err}
		}()
		return done
	}

	firstLocked, release := make(chan struct{}), make(chan struct{})
	held := false
	first := start([]entity.DomainID{x, y}, func(_ context.Context, _ pgx.Tx, lock func() error) error {
		if err := lock(); err != nil || held {
			return err
		}
		held = true
		close(firstLocked)
		select {
		case <-release:
			return nil
		case <-limit.Done():
			return limit.Err()
		}
	})
	select {
	case <-firstLocked:
	case <-limit.Done():
		t.Fatal("the first write did not lock its first item")
	}
	pids := make(chan int32, 2)
	second := start([]entity.DomainID{y, x}, func(ctx context.Context, tx pgx.Tx, lock func() error) error {
		var pid int32
		if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			return err
		}
		select {
		case pids <- pid:
		default:
		}
		return lock()
	})
	select {
	case pid := <-pids:
		waitForLockWait(limit, t, h, pid)
	case <-limit.Done():
		t.Fatal("the second write did not start its first item")
	}
	close(release)

	for name, done := range map[string]<-chan bulkAnswer{"first": first, "second": second} {
		var a bulkAnswer
		select {
		case a = <-done:
		case <-limit.Done():
			t.Fatalf("%s bulk write did not end", name)
		}
		if a.err != nil || len(a.res.Failed) != 0 || len(a.res.Successes) != 2 {
			t.Errorf("%s bulk write: %+v, %v", name, a.res, a.err)
		}
	}
}

// waitForLockWait returns when the backend pid waits on a lock.
func waitForLockWait(ctx context.Context, t *testing.T, h *harness, pid int32) {
	t.Helper()
	for {
		var waiting bool
		err := h.pool.QueryRow(ctx, `SELECT COALESCE(wait_event_type = 'Lock', false) FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&waiting)
		if err != nil {
			t.Fatalf("waiting for the lock wait of backend %d: %v", pid, err)
		}
		if waiting {
			return
		}
	}
}

// The items run in the order of their ids, and the answer and the audit entries keep the order
// of the request.
func TestBulkKeepsTheRequestOrderOfTheAnswerAndTheEntries(t *testing.T) {
	h := newHarness(t)
	a, b, c, d := newID(), newID(), newID(), newID()
	ids := []entity.DomainID{d, c, b, a}
	for _, id := range []entity.DomainID{a, b, d} {
		h.grants.owned[id.Runtime()] = rbac.PermissionUpdate
	}
	var ran []entity.DomainID
	res, err := pipeline.WriteBulk(ctxOf(rbac.User), h.env, testBulk[entity.DomainID, entity.DomainID]{
		req:     bulkReq(rbac.BulkEntities),
		items:   ids,
		targets: domainTargets,
		apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
			ran = append(ran, id)
			if id == b {
				return id, ErrBody
			}
			return id, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ran, []entity.DomainID{a, b, d}) {
		t.Fatalf("the bodies ran for %v", ran)
	}
	if !slices.Equal(res.Successes, []entity.DomainID{d, a}) || len(res.Failed) != 2 || res.Failed[0].ID != c || res.Failed[1].ID != b {
		t.Fatalf("got %+v", res)
	}
	wantCode(t, res.Failed[0].Err, "domain_update_forbidden")
	if !errors.Is(res.Failed[1].Err, ErrBody) {
		t.Fatalf("got %v", res.Failed[1].Err)
	}
	wantResults(t, h, audit.Succeeded, audit.Refused, audit.Failed, audit.Succeeded)
	wantLogCount(t, h, 4)
	for i, e := range h.rec.entries {
		wantTargets(t, e, ids[i].Runtime())
	}
}

// ownedBulk is a testBulk of field rows.
type ownedBulk struct {
	testBulk[entity.DomainID, entity.DomainID]
	owners map[entity.DomainID]entity.DomainID
}

func (b ownedBulk) FieldOwners(_ context.Context, _ pgx.Tx, items []entity.DomainID) ([]entity.RuntimeID, error) {
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		out[i] = b.owners[id].Runtime()
	}
	return out, nil
}

// The field rows run in the order of their owners and then of their ids.
func TestBulkOfFieldRowsRunsInTheOrderOfTheOwners(t *testing.T) {
	h := newHarness(t)
	first, second := newID(), newID()
	a, b, c := newID(), newID(), newID()
	var ran []entity.DomainID
	_, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, ownedBulk{
		testBulk: testBulk[entity.DomainID, entity.DomainID]{
			req:   bulkReq(rbac.BulkFieldOwners),
			items: []entity.DomainID{a, b, c},
			apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
				ran = append(ran, id)
				return id, nil
			},
		},
		owners: map[entity.DomainID]entity.DomainID{a: second, b: first, c: second},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ran, []entity.DomainID{b, a, c}) {
		t.Fatalf("the bodies ran for %v", ran)
	}
}
