package domainstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"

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

func rel(d domain.Domain, r entity.ContainerRegistryID) domain.RegistryRelation {
	return domain.RegistryRelation{DomainID: d.ID, RegistryID: r}
}

func in(items ...domain.RegistryRelation) domain.RegistryRelationsInput {
	return domain.RegistryRelationsInput{Items: items}
}

// stored reads every relation row, sorted.
func (e *env) allRelations(t *testing.T) []domain.RegistryRelation {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT domain_id, container_registry_id FROM domain_container_registry_relations`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []domain.RegistryRelation
	for rows.Next() {
		var r domain.RegistryRelation
		if err := rows.Scan(&r.DomainID, &r.RegistryID); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return sortedPairs(out)
}

func sortedPairs(items []domain.RegistryRelation) []domain.RegistryRelation {
	slices.SortFunc(items, func(a, b domain.RegistryRelation) int {
		return strings.Compare(a.DomainID.String()+a.RegistryID.String(), b.DomainID.String()+b.RegistryID.String())
	})
	return items
}

// wantPairs compares the pairs in the order given.
func wantPairs(t *testing.T, what string, got []domain.RegistryRelation, want ...domain.RegistryRelation) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

// wantRows compares the stored relations, whatever their order.
func (e *env) wantRows(t *testing.T, want ...domain.RegistryRelation) {
	t.Helper()
	wantPairs(t, "rows", e.allRelations(t), sortedPairs(slices.Clone(want))...)
}

// relationOps are the two relation operations, run the same way.
type relationOp struct {
	name   string
	run    func(e *env, ctx context.Context, items domain.RegistryRelationsInput) ([]domain.RegistryRelation, error)
	action string
	code   string
}

func relationOps() []relationOp {
	return []relationOp{
		{"create", func(e *env, ctx context.Context, items domain.RegistryRelationsInput) ([]domain.RegistryRelation, error) {
			return e.store.CreateContainerRegistryRelations(ctx, items)
		}, "create_relation", "create"},
		{"purge", func(e *env, ctx context.Context, items domain.RegistryRelationsInput) ([]domain.RegistryRelation, error) {
			return e.store.PurgeContainerRegistryRelations(ctx, items)
		}, "purge_relation", "soft-delete"},
	}
}

// seed relates the pairs as the superadmin, for a purge to remove.
func (e *env) seed(t *testing.T, items ...domain.RegistryRelation) {
	t.Helper()
	if _, err := e.store.CreateContainerRegistryRelations(e.admin, in(items...)); err != nil {
		t.Fatal(err)
	}
}

func TestCreateContainerRegistryRelations(t *testing.T) {
	t.Run("relates the pairs named and answers them in the order named", func(t *testing.T) {
		e := newEnv(t)
		d1, d2 := e.create(t, "d1"), e.create(t, "d2")
		a, b, c := e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "c")
		items := []domain.RegistryRelation{rel(d2, c), rel(d1, b), rel(d1, a)}
		got, err := e.store.CreateContainerRegistryRelations(e.admin, in(items...))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "created", got, items...)
		e.wantRows(t, items...)
	})
	t.Run("a pair related already is skipped and left out of the answer", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		e.seed(t, rel(d, a))
		got, err := e.store.CreateContainerRegistryRelations(e.admin, in(rel(d, a), rel(d, b)))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "created", got, rel(d, b))
		e.wantRows(t, rel(d, a), rel(d, b))
		got, err = e.store.CreateContainerRegistryRelations(e.admin, in(rel(d, a), rel(d, b)))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "created", got)
	})
	t.Run("another domain keeps its registries", func(t *testing.T) {
		e := newEnv(t)
		d1, d2 := e.create(t, "d1"), e.create(t, "d2")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		e.seed(t, rel(d2, a))
		if _, err := e.store.CreateContainerRegistryRelations(e.admin, in(rel(d1, b))); err != nil {
			t.Fatal(err)
		}
		e.wantRows(t, rel(d2, a), rel(d1, b))
	})
	t.Run("a domain whose purge is requested is a conflict and a deleted one takes the relation", func(t *testing.T) {
		e := newEnv(t)
		ready, purged, deleted := e.create(t, "ready"), e.create(t, "purged"), e.create(t, "deleted")
		a := e.registry(t, "a")
		e.setLife(t, purged.ID, lifePurged)
		e.setLife(t, deleted.ID, lifeDeleted)
		_, err := e.store.CreateContainerRegistryRelations(e.admin, in(rel(ready, a), rel(purged, a)))
		wantCode(t, err, "domain_update_conflict")
		e.wantRows(t)
		if _, err := e.store.CreateContainerRegistryRelations(e.admin, in(rel(ready, a), rel(deleted, a))); err != nil {
			t.Fatal(err)
		}
		e.wantRows(t, rel(ready, a), rel(deleted, a))
	})
}

func TestPurgeContainerRegistryRelations(t *testing.T) {
	t.Run("unrelates the pairs named, answers them in the order named and keeps the others", func(t *testing.T) {
		e := newEnv(t)
		d1, d2 := e.create(t, "d1"), e.create(t, "d2")
		a, b, c := e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "c")
		e.seed(t, rel(d1, a), rel(d1, b), rel(d2, c), rel(d2, a))
		got, err := e.store.PurgeContainerRegistryRelations(e.admin, in(rel(d2, c), rel(d1, a)))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "purged", got, rel(d2, c), rel(d1, a))
		e.wantRows(t, rel(d1, b), rel(d2, a))
	})
	t.Run("a pair that is not related is skipped and left out of the answer", func(t *testing.T) {
		e := newEnv(t)
		d := e.create(t, "d")
		a, b := e.registry(t, "a"), e.registry(t, "b")
		e.seed(t, rel(d, a))
		got, err := e.store.PurgeContainerRegistryRelations(e.admin, in(rel(d, b), rel(d, a)))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "purged", got, rel(d, a))
		e.wantRows(t)
		got, err = e.store.PurgeContainerRegistryRelations(e.admin, in(rel(d, a), rel(d, b)))
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, "purged", got)
	})
	t.Run("a domain whose purge is requested is a conflict and nothing is unrelated", func(t *testing.T) {
		e := newEnv(t)
		ready, purged := e.create(t, "ready"), e.create(t, "purged")
		a := e.registry(t, "a")
		e.seed(t, rel(ready, a), rel(purged, a))
		e.setLife(t, purged.ID, lifePurged)
		_, err := e.store.PurgeContainerRegistryRelations(e.admin, in(rel(ready, a), rel(purged, a)))
		wantCode(t, err, "domain_update_conflict")
		e.wantRows(t, rel(ready, a), rel(purged, a))
	})
}

// Both operations take the same input rules, refuse a caller without the permission as a
// whole and write one audit row.
func TestRegistryRelationOperations(t *testing.T) {
	for _, op := range relationOps() {
		t.Run(op.name+": a pair named twice, no pair and too many pairs are bad requests", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "d")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d, a), rel(d, b))
			_, err := op.run(e, e.admin, in(rel(d, a), rel(d, b), rel(d, a)))
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			_, err = op.run(e, e.admin, in())
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			many := make([]domain.RegistryRelation, domain.MaxBulkItems+1)
			for i := range many {
				many[i] = rel(d, a)
			}
			_, err = op.run(e, e.admin, in(many...))
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			e.wantRows(t, rel(d, a), rel(d, b))
		})
		t.Run(op.name+": a domain or a registry that does not exist is not found and changes nothing", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "d")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d, a))
			missingRegistry := entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))
			missingDomain := domain.Domain{ID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))}
			_, err := op.run(e, e.admin, in(rel(d, a), rel(d, b), rel(d, missingRegistry)))
			wantCode(t, err, "domain_"+op.code+"_not-found")
			_, err = op.run(e, e.admin, in(rel(d, b), rel(missingDomain, a)))
			wantCode(t, err, "domain_"+op.code+"_not-found")
			e.wantRows(t, rel(d, a))
		})
		t.Run(op.name+": a user without the permission is refused as a whole and changes nothing", func(t *testing.T) {
			e := newEnv(t)
			d1, d2 := e.create(t, "d1"), e.create(t, "d2")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d1, a))
			_, err := op.run(e, e.user, in(rel(d1, a), rel(d2, b)))
			if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
				t.Fatalf("err = %v, want Forbidden", err)
			}
			e.wantRows(t, rel(d1, a))
		})
		t.Run(op.name+": one audit row of the relation shape and one denied row for a refusal", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "d")
			a := e.registry(t, "a")
			e.seed(t, rel(d, a))
			before := len(e.audits(t))
			if _, err := op.run(e, e.admin, in(rel(d, a))); err != nil {
				t.Fatal(err)
			}
			rows := e.audits(t)[before:]
			if len(rows) != 1 {
				t.Fatalf("audit rows = %d, want 1", len(rows))
			}
			if r := rows[0]; r.action != op.action || r.kind != "relation" || r.result != audit.Succeeded || len(r.targets) != 0 {
				t.Fatalf("audit row = %+v", r)
			}
			before = len(e.audits(t))
			_, _ = op.run(e, e.user, in(rel(d, a)))
			rows = e.audits(t)[before:]
			if len(rows) != 1 || rows[0].result != audit.Refused || rows[0].kind != "relation" || rows[0].action != op.action {
				t.Fatalf("audit rows = %+v, want one denied relation row", rows)
			}
		})
	}
}
