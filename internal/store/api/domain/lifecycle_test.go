package domainstore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// A statement that changes no row of a domain that exists, as when another request
// committed first, answers the conflict of the request and not a miss.
func TestStatementOnAnExistingDomainInAnotherState(t *testing.T) {
	cases := []struct {
		op   string
		code string
		in   life
	}{
		{"delete", "soft-delete", lifePurged},
		{"restore", "restore", lifePurged},
		{"purge", "purge", lifeReady},
	}
	for _, c := range cases {
		t.Run(c.op+" of a "+string(c.in)+" domain", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setLife(t, d.ID, c.in)
			tx, err := e.pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			_, found, err := e.store.UpdateLifetime(t.Context(), tx, c.op, d.ID)
			if found {
				t.Errorf("found = true, want false")
			}
			wantCode(t, err, "domain_"+c.code+"_conflict")
		})
	}
	t.Run("a domain that does not exist is a miss with no error", func(t *testing.T) {
		e := newEnv(t)
		tx, err := e.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		_, found, err := e.store.UpdateLifetime(t.Context(), tx, "delete", entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
		if found || err != nil {
			t.Fatalf("found = %v, err = %v, want a miss with no error", found, err)
		}
	})
}

type request struct {
	name string
	call func(*env) func(context.Context, entity.DomainID) (domain.Domain, error)
	// from, to are the lifetimes a request that changes the row moves between, category is
	// the category of its history row and code is the errcode operation of its errors.
	from, to life
	category string
	code     string
}

func requests() []request {
	return []request{
		{"soft delete", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.SoftDelete },
			lifeReady, lifeDeleted, "state", "soft-delete"},
		{"restore", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.Restore },
			lifeDeleted, lifeReady, "state", "restore"},
		{"purge", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.Purge },
			lifeDeleted, lifePurged, "desired_state", "purge"},
	}
}

// A soft delete and a restore write state and deleted_at, and a purge request writes
// desired_state only. Each writes the history row and the audit entry, and leaves the
// graph, the row and every other column as it was.
func TestRequestChangesTheLifetimeOnly(t *testing.T) {
	for _, r := range requests() {
		t.Run(r.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setLife(t, d.ID, r.from)
			nodes := e.count(t, `SELECT count(*) FROM virtual_entities`)
			before := e.stored(t, d.ID)
			histBefore := len(e.history(t, d.ID))

			got, err := r.call(e)(e.admin, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != d.ID || got.Name != d.Name || lifeOf(got) != r.to {
				t.Errorf("got %+v, want the same domain at %s", got, r.to)
			}
			st := e.stored(t, d.ID)
			if st.life() != r.to {
				t.Errorf("stored = %+v, want %s", st, r.to)
			}
			if r.to == lifePurged && st.state != before.state {
				t.Errorf("a purge request changed state to %s: the worker does it", st.state)
			}
			if st.deleted != (r.to != lifeReady) {
				t.Errorf("deleted_at set = %v at %s", st.deleted, r.to)
			}
			if !st.updatedAt.After(before.updatedAt) {
				t.Error("updated_at did not move")
			}

			hist := e.history(t, d.ID)
			if len(hist) != histBefore+1 {
				t.Fatalf("history rows = %d, want %d", len(hist), histBefore+1)
			}
			h := hist[len(hist)-1]
			if p, _ := requestctx.ActingUser(e.admin); h.actorID == nil || *h.actorID != p.ID.UUID() {
				t.Errorf("history actor = %v, want the user of the request %s", h.actorID, p.ID)
			}
			wantFrom, wantTo := string(r.from), string(r.to)
			if r.to == lifePurged {
				wantTo = "purged"
			}
			if h.targetType != "domain" || h.category != r.category || h.to != wantTo ||
				(r.category == "desired_state") != (h.from == nil) || (h.from != nil && *h.from != wantFrom) ||
				h.actorType == nil || *h.actorType != "user" || h.result != "success" || h.attempts != 1 {
				t.Errorf("history row = %+v, want %s %s -> %s by a user", h, r.category, r.from, wantTo)
			}

			if n := e.count(t, `SELECT count(*) FROM virtual_entities`); n != nodes {
				t.Errorf("graph nodes = %d, want %d: the cleanup is the worker's", n, nodes)
			}
			if n := e.count(t, `SELECT count(*) FROM domains WHERE id = $1`, d.ID.UUID()); n != 1 {
				t.Error("the row is gone: only the worker deletes it")
			}
			rows := e.audits(t)
			if last := rows[len(rows)-1]; last.result != audit.Succeeded || len(last.targets) != 1 || last.targets[0] != "domain:"+d.ID.String() {
				t.Errorf("audit = %+v", last)
			}
		})
	}
}

// A repeated request returns the domain as it is and writes no history row.
func TestRepeatedRequestChangesNothing(t *testing.T) {
	cases := []struct {
		name string
		call func(*env) func(context.Context, entity.DomainID) (domain.Domain, error)
		at   life
	}{
		{"soft delete of a deleted domain", requests()[0].call, lifeDeleted},
		{"restore of a ready domain", requests()[1].call, lifeReady},
		{"purge of a purge requested domain", requests()[2].call, lifePurged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setLife(t, d.ID, c.at)
			before := e.stored(t, d.ID)
			histBefore := len(e.history(t, d.ID))

			got, err := c.call(e)(e.admin, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != d.ID || lifeOf(got) != c.at {
				t.Errorf("got %+v, want the same domain at %s", got, c.at)
			}
			if st := e.stored(t, d.ID); st != before {
				t.Errorf("stored = %+v, want %+v", st, before)
			}
			if n := len(e.history(t, d.ID)); n != histBefore {
				t.Errorf("history rows = %d, want %d", n, histBefore)
			}
		})
	}
}

func TestRequestConflicts(t *testing.T) {
	cases := []struct {
		name string
		call func(*env) func(context.Context, entity.DomainID) (domain.Domain, error)
		at   life
		code string
	}{
		{"soft delete of a purge requested domain", requests()[0].call, lifePurged, "domain_soft-delete_conflict"},
		{"restore of a purge requested domain", requests()[1].call, lifePurged, "domain_restore_conflict"},
		{"purge of a ready domain", requests()[2].call, lifeReady, "domain_purge_conflict"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setLife(t, d.ID, c.at)
			before := e.stored(t, d.ID)
			histBefore := len(e.history(t, d.ID))

			_, err := c.call(e)(e.admin, d.ID)
			wantCode(t, err, c.code)
			if st := e.stored(t, d.ID); st != before {
				t.Errorf("stored = %+v, want %+v", st, before)
			}
			if n := len(e.history(t, d.ID)); n != histBefore {
				t.Errorf("history rows = %d, want %d", n, histBefore)
			}
			rows := e.audits(t)
			if last := rows[len(rows)-1]; last.result != audit.Failed || last.err == "" {
				t.Errorf("audit = %+v, want a failure", last)
			}
		})
	}
}

// A domain the worker is purging answers a conflict to every request that changes it, and a
// repeated purge request returns it as it is.
func TestRequestsOnAPurgingDomain(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	e.setLife(t, d.ID, lifePurged)
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'purging' WHERE id = $1`, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	before := e.stored(t, d.ID)
	for name, c := range map[string]struct {
		call func(*env) func(context.Context, entity.DomainID) (domain.Domain, error)
		code string
	}{
		"soft delete": {requests()[0].call, "domain_soft-delete_conflict"},
		"restore":     {requests()[1].call, "domain_restore_conflict"},
	} {
		_, err := c.call(e)(e.admin, d.ID)
		if err == nil {
			t.Errorf("%s of a purging domain succeeded", name)
			continue
		}
		wantCode(t, err, c.code)
	}
	got, err := e.store.Purge(e.admin, d.ID)
	if err != nil || got.State != "purging" || lifeOf(got) != lifePurged {
		t.Errorf("purge of a purging domain = %+v, %v", got, err)
	}
	if st := e.stored(t, d.ID); st != before {
		t.Errorf("stored = %+v, want %+v", st, before)
	}
}

func TestRequestErrors(t *testing.T) {
	for _, r := range requests() {
		t.Run(r.name+" of a missing domain", func(t *testing.T) {
			e := newEnv(t)
			_, err := r.call(e)(e.admin, entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
			wantCode(t, err, "domain_"+r.code+"_not-found")
		})
		t.Run(r.name+" by a user", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setLife(t, d.ID, r.from)
			before := e.stored(t, d.ID)
			_, err := r.call(e)(e.user, d.ID)
			wantCode(t, err, "domain_"+r.code+"_forbidden")
			if st := e.stored(t, d.ID); st != before {
				t.Errorf("a refused request changed the row: %+v", st)
			}
			rows := e.audits(t)
			if last := rows[len(rows)-1]; last.result != audit.Refused {
				t.Errorf("audit = %+v, want a refusal", last)
			}
		})
	}
}

func TestRequestWithoutAnActor(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	_, err := e.store.SoftDelete(context.Background(), d.ID)
	wantCode(t, err, "domain_soft-delete_unauthorized")
	if st := e.stored(t, d.ID); st.life() != lifeReady {
		t.Errorf("stored = %+v", st)
	}
}

// The lifetime goes ready, deleted, ready, deleted, purge requested, each change recorded
// once.
func TestLifetimeHistory(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	for _, step := range []func(context.Context, entity.DomainID) (domain.Domain, error){
		e.store.SoftDelete, e.store.Restore, e.store.SoftDelete, e.store.Purge, e.store.Purge,
	} {
		if _, err := step(e.admin, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	want := []struct {
		category string
		from     string // empty for no value
		to       string
	}{
		{"state", "ready", "deleted"},
		{"state", "deleted", "ready"},
		{"state", "ready", "deleted"},
		{"desired_state", "", "purged"},
	}
	hist := e.history(t, d.ID)
	if len(hist) != len(want) {
		t.Fatalf("history rows = %d, want %d: %+v", len(hist), len(want), hist)
	}
	for i, h := range hist {
		from := ""
		if h.from != nil {
			from = *h.from
		}
		if h.category != want[i].category || from != want[i].from || h.to != want[i].to {
			t.Errorf("row %d = %+v, want %+v", i, h, want[i])
		}
	}
	if st := e.stored(t, d.ID); st.desired != "purged" || st.state != "deleted" || !st.deleted {
		t.Errorf("stored = %+v: the worker has not run, so state stays deleted", st)
	}
}

// A monitor passes the gate for a read, as a superadmin does, and is refused a write: it
// holds no bit without a role.
func TestMonitorReadsAndIsRefusedAWrite(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	if _, err := e.store.Get(userCtx(rbac.Monitor), d.ID); err != nil {
		t.Fatalf("monitor read refused: %v", err)
	}
	_, err := e.store.SoftDelete(userCtx(rbac.Monitor), d.ID)
	wantCode(t, err, "domain_soft-delete_forbidden")
}

// Requests that race for the same domain are serialized by the row lock: the first one
// moves it and writes the history row, the others find it moved and write nothing.
func TestConcurrentRequestsWriteOneHistoryRow(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.store.SoftDelete(e.admin, d.ID)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("request %d: %v", i, err)
		}
	}
	if hist := e.history(t, d.ID); len(hist) != 1 {
		t.Errorf("history rows = %d, want 1: %+v", len(hist), hist)
	}
	if st := e.stored(t, d.ID); st.life() != lifeDeleted || !st.deleted {
		t.Errorf("stored = %+v", st)
	}
}

// A restore that overlaps a soft delete of the same domain waits for the row lock, and then
// sees the state the soft delete committed: it restores the domain instead of a conflict.
func TestRestoreOverlappingSoftDeleteSeesCommittedState(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	first, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(t.Context()) }()
	second, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Rollback(t.Context()) }()

	if _, found, err := e.store.UpdateLifetime(t.Context(), first, "delete", d.ID); err != nil || !found {
		t.Fatalf("soft delete: found = %v, err = %v", found, err)
	}
	type result struct {
		got   domain.Domain
		found bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		got, found, err := e.store.UpdateLifetime(t.Context(), second, "restore", d.ID)
		done <- result{got, found, err}
	}()
	select {
	case r := <-done:
		t.Fatalf("the restore did not wait for the row lock: %+v", r)
	case <-time.After(300 * time.Millisecond):
	}
	if err := first.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || !r.found || r.got.State != lifecycle.StateReady {
		t.Errorf("restore = %+v, want the domain restored to ready", r)
	}
}
