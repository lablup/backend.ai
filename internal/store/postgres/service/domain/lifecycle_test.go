package domainstore_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

type request struct {
	name string
	call func(*env) func(context.Context, entity.DomainID) (domain.Domain, error)
	// from, to are the desired states a request that changes the row moves between, and
	// code is the errcode operation of its errors.
	from, to lifecycle.DesiredState
	code     string
}

func requests() []request {
	return []request{
		{"soft delete", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.SoftDelete },
			lifecycle.DesiredReady, lifecycle.DesiredDeleted, "soft-delete"},
		{"restore", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.Restore },
			lifecycle.DesiredDeleted, lifecycle.DesiredReady, "restore"},
		{"purge", func(e *env) func(context.Context, entity.DomainID) (domain.Domain, error) { return e.store.Purge },
			lifecycle.DesiredDeleted, lifecycle.DesiredPurged, "purge"},
	}
}

// A request that changes the lifetime writes desired_state, the request row and the audit
// entry, and leaves state to the worker and everything else as it was.
func TestRequestChangesDesiredStateOnly(t *testing.T) {
	for _, r := range requests() {
		t.Run(r.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setDesired(t, d.ID, r.from)
			nodes := e.count(t, `SELECT count(*) FROM virtual_entities`)
			before := e.stored(t, d.ID)
			histBefore := len(e.history(t, d.ID))

			got, err := r.call(e)(e.admin, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != d.ID || got.Name != d.Name || got.DesiredState != r.to || got.State != domain.State(before.state) {
				t.Errorf("got %+v, want desired %s and state %s", got, r.to, before.state)
			}
			st := e.stored(t, d.ID)
			if st.desired != string(r.to) || st.state != before.state {
				t.Errorf("stored = %+v", st)
			}
			if (r.to == lifecycle.DesiredReady) == st.deleted {
				t.Errorf("deleted_at set = %v for desired state %s", st.deleted, r.to)
			}
			if !st.updatedAt.After(before.updatedAt) {
				t.Error("updated_at did not move")
			}

			hist := e.history(t, d.ID)
			if len(hist) != histBefore+1 {
				t.Fatalf("history rows = %d, want %d", len(hist), histBefore+1)
			}
			h := hist[len(hist)-1]
			if p, _ := rbac.PrincipalFrom(e.admin); h.actorID == nil || *h.actorID != p.UserID.UUID() {
				t.Errorf("history actor = %v, want the user of the request %s", h.actorID, p.UserID)
			}
			if h.targetType != "domain" || h.category != "request" || h.from == nil || *h.from != string(r.from) || h.to != string(r.to) ||
				h.actorType == nil || *h.actorType != "user" || h.actorID == nil || h.result != "success" || h.attempts != 1 {
				t.Errorf("history row = %+v, want request %s -> %s by a user", h, r.from, r.to)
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
		at   lifecycle.DesiredState
	}{
		{"soft delete of a deleted domain", requests()[0].call, lifecycle.DesiredDeleted},
		{"restore of a ready domain", requests()[1].call, lifecycle.DesiredReady},
		{"purge of a purged domain", requests()[2].call, lifecycle.DesiredPurged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setDesired(t, d.ID, c.at)
			before := e.stored(t, d.ID)
			histBefore := len(e.history(t, d.ID))

			got, err := c.call(e)(e.admin, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != d.ID || got.DesiredState != c.at {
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
		at   lifecycle.DesiredState
		code string
	}{
		{"soft delete of a purged domain", requests()[0].call, lifecycle.DesiredPurged, "domain_soft-delete_conflict"},
		{"restore of a purged domain", requests()[1].call, lifecycle.DesiredPurged, "domain_restore_conflict"},
		{"purge of a ready domain", requests()[2].call, lifecycle.DesiredReady, "domain_purge_conflict"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "target")
			e.setDesired(t, d.ID, c.at)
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
			e.setDesired(t, d.ID, r.from)
			before := e.stored(t, d.ID)
			_, err := r.call(e)(e.user, d.ID)
			wantCode(t, err, "domain_"+hardOrSoft(r.code)+"_forbidden")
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

// hardOrSoft is the errcode operation of the permission bit the request needs: a restore
// needs the bit of the soft delete.
func hardOrSoft(code string) string {
	if code == "restore" {
		return "soft-delete"
	}
	return code
}

func TestRequestWithoutAPrincipal(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	_, err := e.store.SoftDelete(context.Background(), d.ID)
	wantCode(t, err, "domain_soft-delete_unauthorized")
	if st := e.stored(t, d.ID); st.desired != "ready" {
		t.Errorf("stored = %+v", st)
	}
}

// The lifetime goes ready, deleted, ready, deleted, purged, each request recorded once.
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
	want := [][2]string{{"ready", "deleted"}, {"deleted", "ready"}, {"ready", "deleted"}, {"deleted", "purged"}}
	hist := e.history(t, d.ID)
	if len(hist) != len(want) {
		t.Fatalf("history rows = %d, want %d: %+v", len(hist), len(want), hist)
	}
	for i, h := range hist {
		if h.from == nil || *h.from != want[i][0] || h.to != want[i][1] {
			t.Errorf("row %d = %+v, want %v", i, h, want[i])
		}
	}
	if st := e.stored(t, d.ID); st.desired != "purged" || st.state != "ready" || !st.deleted {
		t.Errorf("stored = %+v: the worker has not run, so state stays ready", st)
	}
}

// A principal that is not a user of the system role still gets the same refusal for the
// monitor role: only a superadmin passes the gate for now.
func TestMonitorIsRefused(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	_, err := e.store.Get(principalCtx(rbac.Monitor), d.ID)
	wantCode(t, err, "domain_read_forbidden")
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
	if st := e.stored(t, d.ID); st.desired != "deleted" || !st.deleted {
		t.Errorf("stored = %+v", st)
	}
}
