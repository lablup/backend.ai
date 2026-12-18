package runtimeobject_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
)

func t0() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

func newTarget() entity.RuntimeID {
	return entity.RuntimeID{Type: "session", UUID: uuid.Must(uuid.NewV7())}
}

func key(id string) runtimeobject.ObjectKey { return runtimeobject.ObjectKey{Kind: "pod", ID: id} }

func register(t *testing.T, pool *pgxpool.Pool, k runtimeobject.ObjectKey, target entity.RuntimeID) bool {
	t.Helper()
	created, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (bool, error) {
		return runtimeobject.New().Register(t.Context(), tx, k, target)
	})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func record(t *testing.T, pool *pgxpool.Pool, r runtimeobject.Report) runtimeobject.ReportResult {
	t.Helper()
	if r.Observed == nil {
		r.Observed = []byte(`{"phase":"` + r.State + `"}`)
	}
	res, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (runtimeobject.ReportResult, error) {
		return runtimeobject.New().Record(t.Context(), tx, r)
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// observations returns the observed states of the history of target, newest first.
func observations(t *testing.T, pool *pgxpool.Pool, target entity.RuntimeID) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT observed_state FROM runtime_observations
		WHERE target_id = $1 AND target_type = $2 ORDER BY created_at DESC, id DESC`, target.UUID, string(target.Type))
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRegisterIsIdempotentAndKeepsTheTarget(t *testing.T) {
	pool := dbtest.New(t)
	target := newTarget()
	k := key("p1")
	if !register(t, pool, k, target) {
		t.Fatal("first Register created = false, want true")
	}
	if register(t, pool, k, target) {
		t.Fatal("second Register created = true, want false for the same target")
	}
	got, err := runtimeobject.New().ByTarget(t.Context(), pool, target)
	if err != nil || len(got) != 1 || got[0].Key != k || got[0].Target != target || got[0].ObservedState != "" || !got[0].ObservedAt.IsZero() {
		t.Fatalf("ByTarget = %+v, err %v; want one object with no observation", got, err)
	}
	_, err = dbtest.InTxValue(t, pool, func(tx pgx.Tx) (bool, error) {
		return runtimeobject.New().Register(t.Context(), tx, k, newTarget())
	})
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Register of the key of another target = %v, want Conflict", err)
	}
}

func TestRecordAddsHistoryOnlyWhenTheStateChanges(t *testing.T) {
	pool := dbtest.New(t)
	target := newTarget()
	k := key("p1")
	register(t, pool, k, target)

	steps := []struct {
		name             string
		state            string
		at               time.Time
		applied, changed bool
		wantState        string
		wantHistory      int
	}{
		{"first report", "running", t0(), true, true, "running", 1},
		{"same state, newer", "running", t0().Add(time.Second), true, false, "running", 1},
		{"older report", "terminated", t0().Add(-time.Hour), false, false, "running", 1},
		{"equal time", "terminated", t0().Add(time.Second), false, false, "running", 1},
		{"state change", "terminated", t0().Add(2 * time.Second), true, true, "terminated", 2},
	}
	for _, s := range steps {
		res := record(t, pool, runtimeobject.Report{Key: k, State: s.state, At: s.at})
		if !res.Found || res.Target != target || res.Applied != s.applied || res.Changed != s.changed {
			t.Fatalf("%s: result = %+v, want applied %v changed %v", s.name, res, s.applied, s.changed)
		}
		o, err := runtimeobject.New().Get(t.Context(), pool, k)
		if err != nil || o.ObservedState != s.wantState {
			t.Fatalf("%s: object = %+v, err %v; want state %s", s.name, o, err, s.wantState)
		}
		if h := observations(t, pool, target); len(h) != s.wantHistory {
			t.Fatalf("%s: history = %d rows, want %d", s.name, len(h), s.wantHistory)
		}
	}
	o, _ := runtimeobject.New().Get(t.Context(), pool, k)
	if !o.ObservedAt.Equal(t0().Add(2*time.Second)) || string(o.Observed) != `{"phase": "terminated"}` {
		t.Fatalf("object = %+v, want the latest report", o)
	}
	if h := observations(t, pool, target); !slices.Equal(h, []string{"terminated", "running"}) {
		t.Fatalf("history = %v, want terminated before running", h)
	}
}

func TestRecordOfAnUnknownObjectWritesNothing(t *testing.T) {
	pool := dbtest.New(t)
	if res := record(t, pool, runtimeobject.Report{Key: key("none"), State: "running", At: t0()}); res.Found || res.Applied || res.Changed {
		t.Fatalf("result = %+v, want not found", res)
	}
}

func TestPurgeTargetsDeletesTheObjectsAndTheirHistory(t *testing.T) {
	pool := dbtest.New(t)
	gone, kept := newTarget(), newTarget()
	for _, p := range []struct {
		k      runtimeobject.ObjectKey
		target entity.RuntimeID
	}{{key("a"), gone}, {key("b"), gone}, {key("c"), kept}} {
		register(t, pool, p.k, p.target)
		record(t, pool, runtimeobject.Report{Key: p.k, State: "running", At: t0()})
	}
	n, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (int64, error) {
		return runtimeobject.New().PurgeTargets(t.Context(), tx, []entity.RuntimeID{gone})
	})
	if err != nil || n != 2 {
		t.Fatalf("PurgeTargets = %d, err %v; want 2", n, err)
	}
	if got, _ := runtimeobject.New().ByTarget(t.Context(), pool, gone); len(got) != 0 {
		t.Errorf("objects of the purged target = %+v, want none", got)
	}
	if h := observations(t, pool, gone); len(h) != 0 {
		t.Errorf("history of the purged target = %+v, want none", h)
	}
	if got, _ := runtimeobject.New().ByTarget(t.Context(), pool, kept); len(got) != 1 {
		t.Errorf("objects of the other target = %+v, want one", got)
	}
	if h := observations(t, pool, kept); len(h) != 1 {
		t.Errorf("history of the other target = %+v, want one", h)
	}
}

// Two reports of one object in two transactions apply one after the other, the newer one last.
func TestRecordLocksTheObject(t *testing.T) {
	pool := dbtest.New(t)
	target := newTarget()
	k := key("p1")
	register(t, pool, k, target)
	first := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			if _, err := runtimeobject.New().Record(t.Context(), tx, runtimeobject.Report{Key: k, State: "running", At: t0()}); err != nil {
				return err
			}
			close(first)
			<-release
			return nil
		})
	}()
	<-first
	type reported struct {
		res runtimeobject.ReportResult
		err error
	}
	second := make(chan reported, 1)
	go func() {
		var out reported
		out.err = pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			var err error
			out.res, err = runtimeobject.New().Record(t.Context(), tx, runtimeobject.Report{Key: k, State: "terminated", Observed: []byte(`{"phase":"terminated"}`), At: t0().Add(time.Second)})
			return err
		})
		second <- out
	}()
	// The second report waits for the row lock of the first until it commits.
	for waiting := 0; waiting == 0; {
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%FOR UPDATE%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		select {
		case <-second:
			t.Fatal("the second report did not wait for the lock of the first")
		default:
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out := <-second
	if out.err != nil {
		t.Fatal(out.err)
	}
	if !out.res.Changed {
		t.Fatalf("second result = %+v, want a state change after the first", out.res)
	}
	if h := observations(t, pool, target); len(h) != 2 {
		t.Fatalf("history = %d rows, want 2", len(h))
	}
}

// Merge adds keys to the observed values and keeps the others, the state, the time and the
// history; an object that does not exist is NotFound.
func TestMergeAddsKeysAndKeepsTheObservation(t *testing.T) {
	pool := dbtest.New(t)
	target := newTarget()
	k := key("p1")
	register(t, pool, k, target)
	record(t, pool, runtimeobject.Report{Key: k, State: "terminated", At: t0(), Observed: []byte(`{"exit_code": 3}`)})
	w := runtimeobject.New()
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		found, err := w.Merge(t.Context(), tx, k, []byte(`{"released": true}`))
		if err == nil && !found {
			err = errors.New("the object is not found")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	o, err := w.Get(t.Context(), pool, k)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(o.Observed, &body); err != nil {
		t.Fatal(err)
	}
	if o.ObservedState != "terminated" || !o.ObservedAt.Equal(t0()) || len(body) != 2 || body["exit_code"] != float64(3) || body["released"] != true {
		t.Errorf("object = %+v observed %s, want the state and time kept and the key added", o, o.Observed)
	}
	if got := observations(t, pool, target); len(got) != 1 {
		t.Errorf("history = %v, want one row", got)
	}
	found, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (bool, error) {
		return w.Merge(t.Context(), tx, key("none"), []byte(`{}`))
	})
	if err != nil || found {
		t.Errorf("Merge of an unknown object = %v, %v, want not found and no error", found, err)
	}
}
