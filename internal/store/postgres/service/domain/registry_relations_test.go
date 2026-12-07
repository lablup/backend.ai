package domainstore_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
)

// registry makes a container registry row.
func (e *env) registry(t *testing.T, name string) entity.ContainerRegistryID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (url, registry_name) VALUES ($1, $2) RETURNING id`, "https://"+name+".example.com", name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	reg := entity.NewID[entity.ContainerRegistryKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, reg.Runtime()); err != nil {
		t.Fatalf("provision the node of registry %s: %v", name, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return reg
}

// related reads the registries a domain is related to, sorted.
func (e *env) related(t *testing.T, id entity.DomainID) []entity.ContainerRegistryID {
	t.Helper()
	rows, err := e.pool.Query(t.Context(),
		`SELECT container_registry_id FROM domain_container_registry_relations WHERE domain_id = $1`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []entity.ContainerRegistryID
	for rows.Next() {
		var r entity.ContainerRegistryID
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return sortedByText(out)
}

func sortedByText(ids []entity.ContainerRegistryID) []entity.ContainerRegistryID {
	slices.SortFunc(ids, func(a, b entity.ContainerRegistryID) int {
		switch {
		case a.String() < b.String():
			return -1
		case a.String() > b.String():
			return 1
		}
		return 0
	})
	return ids
}

func wantRegistries(t *testing.T, what string, got []entity.ContainerRegistryID, want ...entity.ContainerRegistryID) {
	t.Helper()
	if !slices.Equal(sortedByText(slices.Clone(got)), sortedByText(slices.Clone(want))) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func TestUpdateContainerRegistryRelations(t *testing.T) {
	t.Run("relates the registries named and answers them as linked", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		got, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a, b}})
		if err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "linked", got.Linked, a, b)
		wantRegistries(t, "unlinked", got.Unlinked)
		wantRegistries(t, "rows", e.related(t, d.ID), a, b)
	})
	t.Run("replaces the list: a new one is linked, a missing one unlinked, a kept one stays", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b, c := e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "c")
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a, b}}); err != nil {
			t.Fatal(err)
		}
		got, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{b, c}})
		if err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "linked", got.Linked, c)
		wantRegistries(t, "unlinked", got.Unlinked, a)
		wantRegistries(t, "rows", e.related(t, d.ID), b, c)
	})
	t.Run("an unchanged list changes nothing", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a := e.registry(t, "a")
		in := domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a}}
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, in); err != nil {
			t.Fatal(err)
		}
		got, err := e.store.UpdateContainerRegistryRelations(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "linked", got.Linked)
		wantRegistries(t, "unlinked", got.Unlinked)
		wantRegistries(t, "rows", e.related(t, d.ID), a)
	})
	t.Run("an empty list unrelates every registry", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a, b}}); err != nil {
			t.Fatal(err)
		}
		got, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID})
		if err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "unlinked", got.Unlinked, a, b)
		wantRegistries(t, "rows", e.related(t, d.ID))
	})
	t.Run("another domain keeps its registries", func(t *testing.T) {
		e := newEnv(t)
		d, other := e.create(t, "d"), e.create(t, "other")
		a := e.registry(t, "a")
		for _, id := range []entity.DomainID{d.ID, other.ID} {
			if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: id, RegistryIDs: []entity.ContainerRegistryID{a}}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID}); err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "rows of the other", e.related(t, other.ID), a)
	})
	t.Run("a registry named twice is refused and changes nothing", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a}}); err != nil {
			t.Fatal(err)
		}
		_, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{b, b}})
		wantCode(t, err, "domain_update_bad-request")
		wantRegistries(t, "rows", e.related(t, d.ID), a)
	})
	t.Run("a domain or a registry that does not exist is not found and changes nothing", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a := e.registry(t, "a")
		missing := entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))
		_, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a, missing}})
		wantCode(t, err, "domain_update_not-found")
		wantRegistries(t, "rows", e.related(t, d.ID))
		_, err = e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), RegistryIDs: []entity.ContainerRegistryID{a}})
		wantCode(t, err, "domain_update_not-found")
	})
	t.Run("a domain whose purge is requested is a conflict and a deleted one is updated", func(t *testing.T) {
		e := newEnv(t)
		purged, deleted := e.create(t, "purged"), e.create(t, "deleted")
		a := e.registry(t, "a")
		e.setLife(t, purged.ID, lifePurged)
		e.setLife(t, deleted.ID, lifeDeleted)
		_, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: purged.ID, RegistryIDs: []entity.ContainerRegistryID{a}})
		wantCode(t, err, "domain_update_conflict")
		wantRegistries(t, "rows", e.related(t, purged.ID))
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: deleted.ID, RegistryIDs: []entity.ContainerRegistryID{a}}); err != nil {
			t.Fatal(err)
		}
		wantRegistries(t, "rows", e.related(t, deleted.ID), a)
	})
	t.Run("a user without the permission is refused and changes nothing", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a := e.registry(t, "a")
		_, err := e.store.UpdateContainerRegistryRelations(e.user, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a}})
		if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
			t.Fatalf("err = %v, want Forbidden", err)
		}
		wantRegistries(t, "rows", e.related(t, d.ID))
	})
	t.Run("one audit row of the relation shape, with no entity", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a := e.registry(t, "a")
		before := len(e.audits(t))
		if _, err := e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a}}); err != nil {
			t.Fatal(err)
		}
		rows := e.audits(t)[before:]
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1", len(rows))
		}
		r := rows[0]
		if r.action != "update_domain_container_registry_relations" || r.kind != "relation" || r.result != audit.Succeeded || len(r.targets) != 0 {
			t.Fatalf("audit row = %+v", r)
		}
	})
	t.Run("a refusal leaves one denied audit row", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a := e.registry(t, "a")
		before := len(e.audits(t))
		_, _ = e.store.UpdateContainerRegistryRelations(e.user, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: []entity.ContainerRegistryID{a}})
		rows := e.audits(t)[before:]
		if len(rows) != 1 || rows[0].result != audit.Refused || rows[0].kind != "relation" {
			t.Fatalf("audit rows = %+v, want one denied relation row", rows)
		}
	})
}

// waitForLockWaiters waits until n statements wait for a lock.
func (e *env) waitForLockWaiters(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if e.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d statements did not wait for a lock", n)
}

// Two updates of the same domain run one after another, so the list of the later one is the
// result and not the union of both.
func TestOverlappingRegistryUpdatesEndWithTheLastList(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "d")
	a, b := e.registry(t, "a"), e.registry(t, "b")
	holder, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(t.Context()) }()
	if _, err := holder.Exec(t.Context(), `SELECT id FROM domains WHERE id = $1 FOR UPDATE`, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, list := range [][]entity.ContainerRegistryID{{a}, {b}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.store.UpdateContainerRegistryRelations(e.admin, domain.RegistryRelationsInput{DomainID: d.ID, RegistryIDs: list})
		}()
		e.waitForLockWaiters(t, i+1)
	}
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	wantRegistries(t, "rows", e.related(t, d.ID), b)
}
