package domainstore_test

import (
	"context"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// A create is one transaction with its graph writes: when the preset roles cannot be
// written, the row and the node do not stay, and the failure is audited.
func TestCreateIsAtomicWithTheGraphWrites(t *testing.T) {
	e := newEnv(t)
	e.addPreset(t, "admin", map[string][]int16{"domain": {1}})
	for _, q := range []string{
		`CREATE FUNCTION refuse_roles() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'roles are closed'; END $$`,
		`CREATE TRIGGER refuse_roles BEFORE INSERT ON roles FOR EACH ROW EXECUTE FUNCTION refuse_roles()`,
	} {
		if _, err := e.pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.store.Create(e.admin, domain.CreateInput{Name: "broken"}); err == nil {
		t.Fatal("expected an error")
	}
	if n := e.count(t, `SELECT count(*) FROM domains`); n != 0 {
		t.Errorf("domains = %d: the row of a failed create stays", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type NOT IN ('global', 'scheduling_profile', 'retention_policy', 'metric_preset', 'resource_slot_type', 'resource_policy', 'storage_policy', 'app_config_definition', 'app_config_allow_list', 'ingress_gateway_group')`); n != 0 {
		t.Errorf("graph nodes = %d: the node of a failed create stays", n)
	}
	rows := e.audits(t)
	if len(rows) != 1 || rows[0].result != audit.Failed || rows[0].err == "" {
		t.Errorf("audit = %+v, want one failure", rows)
	}
}

// Two purge requests at once: the second finds the domain purged and returns it, and the
// request is recorded once.
func TestConcurrentPurgeRecordsOnce(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	e.setLife(t, d.ID, lifeDeleted)

	var wg sync.WaitGroup
	results := make([]domain.Domain, 4)
	errs := make([]error, len(results))
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.store.Purge(e.admin, d.ID)
		}()
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || lifeOf(results[i]) != lifePurged {
			t.Errorf("purge %d = %+v, %v", i, results[i], errs[i])
		}
	}
	purges := 0
	for _, h := range e.history(t, d.ID) {
		if h.to == "purged" {
			purges++
		}
	}
	if purges != 1 {
		t.Errorf("purge request rows = %d, want 1", purges)
	}
}

// A delete and a restore at once end in one of the two states, with a request row for
// each request that changed the row.
func TestConcurrentDeleteAndRestoreStayConsistent(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	var wg sync.WaitGroup
	for _, call := range []func(context.Context, entity.DomainID) (domain.Domain, error){e.store.SoftDelete, e.store.Restore} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := call(e.admin, d.ID); err != nil {
				t.Errorf("request: %v", err)
			}
		}()
	}
	wg.Wait()
	hist := e.history(t, d.ID)
	cur := "ready"
	for _, h := range hist {
		if h.from == nil || *h.from != cur {
			t.Fatalf("history does not chain: %+v", hist)
		}
		cur = h.to
	}
	if st := e.stored(t, d.ID); st.state != cur {
		t.Errorf("state = %s, last change %s", st.state, cur)
	}
}
