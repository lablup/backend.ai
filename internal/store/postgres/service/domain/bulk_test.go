package domainstore_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

func newID() entity.DomainID { return entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())) }

func successIDs(r query.Partial[entity.DomainID, domain.Domain]) []entity.DomainID {
	out := make([]entity.DomainID, len(r.Successes))
	for i, d := range r.Successes {
		out[i] = d.ID
	}
	return out
}

// failureCodes maps each failed id to the error code of its reason.
func failureCodes(t *testing.T, r query.Partial[entity.DomainID, domain.Domain]) map[entity.DomainID]string {
	t.Helper()
	out := map[entity.DomainID]string{}
	for _, f := range r.Failed {
		var ec *errcode.Error
		if !errors.As(f.Err, &ec) {
			t.Fatalf("failure of %s is not an errcode error: %v", f.ID, f.Err)
		}
		out[f.ID] = ec.Code()
	}
	return out
}

type bulkCall func(*env, context.Context, []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error)

func bulkCalls() map[string]struct {
	call bulkCall
	// the desired state an item must have to succeed, and the one it has afterwards
	from, to lifecycle.DesiredState
	code     string
	action   string
} {
	return map[string]struct {
		call     bulkCall
		from, to lifecycle.DesiredState
		code     string
		action   string
	}{
		"soft delete": {func(e *env, c context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkSoftDelete(c, ids)
		}, lifecycle.DesiredReady, lifecycle.DesiredDeleted, "soft-delete", "partial_bulk_delete_domains"},
		"restore": {func(e *env, c context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkRestore(c, ids)
		}, lifecycle.DesiredDeleted, lifecycle.DesiredReady, "restore", "partial_bulk_restore_domains"},
		"purge": {func(e *env, c context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkPurge(c, ids)
		}, lifecycle.DesiredDeleted, lifecycle.DesiredPurged, "purge", "partial_bulk_purge_domains"},
	}
}

// One partial bulk request that has a domain it changes, one the state does not allow,
// a missing one, and one that already is as asked.
func TestPartialBulkRequests(t *testing.T) {
	for name, c := range bulkCalls() {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ok1, ok2 := e.create(t, "ok1"), e.create(t, "ok2")
			e.setDesired(t, ok1.ID, c.from)
			e.setDesired(t, ok2.ID, c.from)
			// The state the request refuses: a purged domain, or for a purge a ready one.
			refused := e.create(t, "refused")
			if c.to == lifecycle.DesiredPurged {
				e.setDesired(t, refused.ID, lifecycle.DesiredReady)
			} else {
				e.setDesired(t, refused.ID, lifecycle.DesiredPurged)
			}
			same := e.create(t, "same")
			e.setDesired(t, same.ID, c.to)
			missing := newID()
			histBefore := e.count(t, `SELECT count(*) FROM transition_history`)
			auditBefore := len(e.audits(t))

			res, err := c.call(e, e.admin, []entity.DomainID{ok1.ID, refused.ID, missing, same.ID, ok2.ID})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := successIDs(res), []entity.DomainID{ok1.ID, same.ID, ok2.ID}; !slices.Equal(got, want) {
				t.Errorf("successes = %v, want %v", got, want)
			}
			for _, d := range res.Successes {
				if d.DesiredState != c.to {
					t.Errorf("%s is %s, want %s", d.Name, d.DesiredState, c.to)
				}
			}
			codes := failureCodes(t, res)
			if len(codes) != 2 || codes[refused.ID] != "domain_"+c.code+"_conflict" || codes[missing] != "domain_"+c.code+"_not-found" {
				t.Errorf("failures = %v", codes)
			}
			if got := []entity.DomainID{res.Failed[0].ID, res.Failed[1].ID}; !slices.Equal(got, []entity.DomainID{refused.ID, missing}) {
				t.Errorf("failed in request order: %v", got)
			}

			for _, d := range []domain.Domain{ok1, ok2} {
				if st := e.stored(t, d.ID); st.desired != string(c.to) {
					t.Errorf("%s stored desired_state = %s", d.Name, st.desired)
				}
			}
			// Only the two changed rows have a request row.
			if n := e.count(t, `SELECT count(*) FROM transition_history`); n != histBefore+2 {
				t.Errorf("history rows = %d, want %d", n, histBefore+2)
			}
			// Every item has an audit entry in request order with how it ended.
			rows := e.audits(t)[auditBefore:]
			want := []audit.Result{audit.Succeeded, audit.Failed, audit.Failed, audit.Succeeded, audit.Succeeded}
			if len(rows) != len(want) {
				t.Fatalf("audit rows = %d, want %d", len(rows), len(want))
			}
			targets := []entity.DomainID{ok1.ID, refused.ID, missing, same.ID, ok2.ID}
			for i, r := range rows {
				if r.action != c.action || r.result != want[i] || len(r.targets) != 1 || r.targets[0] != "domain:"+targets[i].String() {
					t.Errorf("audit %d = %+v, want %s %v on %s", i, r, c.action, want[i], targets[i])
				}
				if (want[i] == audit.Failed) != (r.err != "") {
					t.Errorf("audit %d error = %q", i, r.err)
				}
			}
		})
	}
}

// A failed item undoes only its own writes: the items before and after it commit.
func TestPartialBulkUpdateKeepsTheOtherItems(t *testing.T) {
	e := newEnv(t)
	a, b, c, taken := e.create(t, "a"), e.create(t, "b"), e.create(t, "c"), e.create(t, "taken")
	if _, err := e.store.Update(e.admin, c.ID, domain.UpdateInput{Description: patch.Set("old")}); err != nil {
		t.Fatal(err)
	}
	gone := e.create(t, "gone")
	e.setDesired(t, gone.ID, lifecycle.DesiredPurged)
	missing, nullName := newID(), newID()
	auditBefore := len(e.audits(t))

	res, err := e.store.PartialBulkUpdate(e.admin, []domain.UpdateItem{
		{ID: a.ID, Input: domain.UpdateInput{Name: patch.Set(entity.DomainName("a2")), Description: patch.Set("first")}},
		// The name is in use: the unique violation aborts the savepoint of this item only.
		{ID: b.ID, Input: domain.UpdateInput{Description: patch.Set("lost"), Name: patch.Set(entity.DomainName("taken"))}},
		{ID: gone.ID, Input: domain.UpdateInput{Description: patch.Set("x")}},
		{ID: missing, Input: domain.UpdateInput{Description: patch.Set("x")}},
		{ID: c.ID, Input: domain.UpdateInput{Description: patch.Null[string](), Name: patch.Set(entity.DomainName("c2"))}},
		{ID: taken.ID, Input: domain.UpdateInput{Description: patch.Set(strings.Repeat("a", 513))}},
		{ID: nullName, Input: domain.UpdateInput{Name: patch.Null[entity.DomainName]()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := successIDs(res), []entity.DomainID{a.ID, c.ID}; !slices.Equal(got, want) {
		t.Errorf("successes = %v, want %v", got, want)
	}
	if res.Successes[0].Name != "a2" || res.Successes[1].Name != "c2" || res.Successes[1].Description != nil {
		t.Errorf("successes = %+v", res.Successes)
	}
	codes := failureCodes(t, res)
	want := map[entity.DomainID]string{
		b.ID: "domain_update_conflict", gone.ID: "domain_update_conflict", missing: "domain_update_not-found",
		taken.ID: "domain_update_bad-request", nullName: "domain_update_bad-request",
	}
	for id, code := range want {
		if codes[id] != code {
			t.Errorf("failure of %s = %q, want %q", id, codes[id], code)
		}
	}
	if len(res.Failed) != len(want) {
		t.Errorf("failures = %d, want %d", len(res.Failed), len(want))
	}

	rows := e.audits(t)[auditBefore:]

	// The items before and after the failures are written; the failed item is not.
	got, err := e.store.Get(e.admin, b.ID)
	if err != nil || got.Name != "b" || got.Description != nil {
		t.Errorf("b = %+v, %v: a failed item must leave no write", got, err)
	}
	if got, err := e.store.Get(e.admin, a.ID); err != nil || got.Name != "a2" {
		t.Errorf("a = %+v, %v", got, err)
	}
	wantResults := []audit.Result{audit.Succeeded, audit.Failed, audit.Failed, audit.Failed, audit.Succeeded, audit.Failed, audit.Failed}
	if len(rows) != len(wantResults) {
		t.Fatalf("audit rows = %d, want %d", len(rows), len(wantResults))
	}
	for i, r := range rows {
		if r.action != "partial_bulk_update_domains" || r.result != wantResults[i] {
			t.Errorf("audit %d = %+v, want %v", i, r, wantResults[i])
		}
	}
}

// The gate decides every item of a partial bulk operation. A caller it refuses has every
// item in Failed with a forbidden error, nothing written and a refusal audited per item.
func TestPartialBulkRefusedByTheGate(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "a"), e.create(t, "b")
	e.setDesired(t, b.ID, lifecycle.DesiredDeleted)
	auditBefore := len(e.audits(t))
	histBefore := e.count(t, `SELECT count(*) FROM transition_history`)

	calls := map[string]func() (query.Partial[entity.DomainID, domain.Domain], error){
		"update": func() (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkUpdate(e.user, []domain.UpdateItem{
				{ID: a.ID, Input: domain.UpdateInput{Description: patch.Set("x")}}, {ID: b.ID, Input: domain.UpdateInput{Description: patch.Set("x")}}})
		},
		"soft delete": func() (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkSoftDelete(e.user, []entity.DomainID{a.ID, b.ID})
		},
		"restore": func() (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkRestore(e.user, []entity.DomainID{a.ID, b.ID})
		},
		"purge": func() (query.Partial[entity.DomainID, domain.Domain], error) {
			return e.store.PartialBulkPurge(e.user, []entity.DomainID{a.ID, b.ID})
		},
	}
	// A denied item carries the errcode operation of the single operation.
	wantOp := map[string]string{"update": "update", "soft delete": "soft-delete", "restore": "restore", "purge": "purge"}
	n := 0
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			res, err := call()
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Successes) != 0 || len(res.Failed) != 2 {
				t.Fatalf("result = %+v", res)
			}
			for i, f := range res.Failed {
				var ec *errcode.Error
				if !errors.As(f.Err, &ec) || ec.Kind != errcode.Forbidden || f.ID != []entity.DomainID{a.ID, b.ID}[i] {
					t.Errorf("failure %d = %+v", i, f)
				}
				if want := "domain_" + wantOp[name] + "_forbidden"; ec.Code() != want {
					t.Errorf("failure %d code = %s, want %s", i, ec.Code(), want)
				}
			}
			n += 2
		})
	}
	if st := e.stored(t, a.ID); st.desired != "ready" {
		t.Errorf("a = %+v", st)
	}
	if st := e.stored(t, b.ID); st.desired != "deleted" {
		t.Errorf("b = %+v", st)
	}
	if got := e.count(t, `SELECT count(*) FROM transition_history`); got != histBefore {
		t.Errorf("history rows = %d, want %d", got, histBefore)
	}
	rows := e.audits(t)[auditBefore:]
	if len(rows) != n {
		t.Fatalf("audit rows = %d, want %d", len(rows), n)
	}
	for _, r := range rows {
		if r.result != audit.Refused {
			t.Errorf("audit = %+v, want a refusal", r)
		}
	}
}

func TestPartialBulkWithoutAPrincipalIsAnError(t *testing.T) {
	e := newEnv(t)
	a := e.create(t, "a")
	_, err := e.store.PartialBulkSoftDelete(context.Background(), []entity.DomainID{a.ID})
	wantCode(t, err, "domain_soft-delete_unauthorized")
	if st := e.stored(t, a.ID); st.desired != "ready" {
		t.Errorf("a = %+v", st)
	}
}

func TestPartialBulkRejectsABadList(t *testing.T) {
	e := newEnv(t)
	a := e.create(t, "a")
	many := make([]entity.DomainID, domain.MaxBulkItems+1)
	for i := range many {
		many[i] = newID()
	}
	manyItems := make([]domain.UpdateItem, len(many))
	for i, id := range many {
		manyItems[i] = domain.UpdateItem{ID: id}
	}
	cases := []struct {
		name string
		call func() error
		code string
	}{
		{"empty soft delete", func() error { _, err := e.store.PartialBulkSoftDelete(e.admin, nil); return err }, "domain_soft-delete_bad-request"},
		{"repeated restore", func() error {
			_, err := e.store.PartialBulkRestore(e.admin, []entity.DomainID{a.ID, a.ID})
			return err
		}, "domain_restore_bad-request"},
		{"101 purges", func() error { _, err := e.store.PartialBulkPurge(e.admin, many); return err }, "domain_purge_bad-request"},
		{"empty update", func() error { _, err := e.store.PartialBulkUpdate(e.admin, nil); return err }, "domain_update_bad-request"},
		{"101 updates", func() error { _, err := e.store.PartialBulkUpdate(e.admin, manyItems); return err }, "domain_update_bad-request"},
		{"repeated update", func() error {
			_, err := e.store.PartialBulkUpdate(e.admin, []domain.UpdateItem{{ID: a.ID}, {ID: a.ID}})
			return err
		}, "domain_update_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantCode(t, c.call(), c.code) })
	}
	// The list is checked before the transaction: nothing is audited.
	if n := len(e.audits(t)); n != 1 {
		t.Errorf("audit rows = %d, want only the create", n)
	}
}

// The maximum list of 100 domains is processed.
func TestPartialBulkOfTheMaximumSize(t *testing.T) {
	e := newEnv(t)
	ids := make([]entity.DomainID, domain.MaxBulkItems)
	for i := range ids {
		ids[i] = e.create(t, "d"+strings.Repeat("x", i%3)+string(rune('a'+i/26))+string(rune('a'+i%26))).ID
	}
	res, err := e.store.PartialBulkSoftDelete(e.admin, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != domain.MaxBulkItems || len(res.Failed) != 0 {
		t.Errorf("successes = %d, failed = %d", len(res.Successes), len(res.Failed))
	}
}
