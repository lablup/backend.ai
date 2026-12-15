package domainstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// registry makes a container registry server with a namespace and returns the namespace.
func (e *env) registry(t *testing.T, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id) INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id`, name, "https://"+name+".example.com").Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	reg := entity.NewID[entity.ContainerRegistryNamespaceKind](id)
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

func rel(d domain.Domain, r entity.ContainerRegistryNamespaceID) domain.RegistryRelation {
	return domain.RegistryRelation{DomainID: d.ID, RegistryID: r}
}

// stored reads every relation row, sorted.
func (e *env) allRelations(t *testing.T) []domain.RegistryRelation {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT domain_id, namespace_id FROM domain_container_registry_relations`)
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

// relationOp is one of the two partial bulk operations, run the same way.
type relationOp struct {
	name   string
	run    func(e *env, ctx context.Context, items []domain.RegistryRelation) (domainstore.RegistryRelations, error)
	action string
	code   string
}

func relationOps() []relationOp {
	return []relationOp{
		{"link", func(e *env, ctx context.Context, items []domain.RegistryRelation) (domainstore.RegistryRelations, error) {
			return e.store.Registries().PartialBulkLink(ctx, items)
		}, "partial_bulk_link_domain_container_registries", "create"},
		{"unlink", func(e *env, ctx context.Context, items []domain.RegistryRelation) (domainstore.RegistryRelations, error) {
			return e.store.Registries().PartialBulkUnlink(ctx, items)
		}, "partial_bulk_unlink_domain_container_registries", "purge"},
	}
}

// seed relates the pairs as the superadmin, for an unlink to remove.
func (e *env) seed(t *testing.T, items ...domain.RegistryRelation) {
	t.Helper()
	res, err := e.store.Registries().PartialBulkLink(e.admin, items)
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("seed: %+v, %v", res, err)
	}
}

// wantFailed compares the failed pairs and their error codes, in the order named.
func wantFailed(t *testing.T, got []query.Failure[domain.RegistryRelation], want ...failure) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("failed = %+v, want %d failures", got, len(want))
	}
	for i, f := range got {
		if f.ID != want[i].pair {
			t.Fatalf("failure %d is %v, want %v", i, f.ID, want[i].pair)
		}
		wantCode(t, f.Err, want[i].code)
	}
}

type failure struct {
	pair domain.RegistryRelation
	code string
}

func TestPartialBulkLinkRegistries(t *testing.T) {
	e := newEnv(t)
	ready, other, deleted, purged := e.create(t, "ready"), e.create(t, "other"), e.create(t, "deleted"), e.create(t, "purged")
	a, b, c := e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "c")
	e.setLife(t, deleted.ID, lifeDeleted)
	e.setLife(t, purged.ID, lifePurged)
	e.seed(t, rel(ready, a))
	missingRegistry := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	missingDomain := domain.Domain{ID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))}

	res, err := e.store.Registries().PartialBulkLink(e.admin, []domain.RegistryRelation{
		rel(ready, b), // linked
		rel(ready, a), // linked already
		rel(other, c), // linked
		rel(ready, missingRegistry),
		rel(missingDomain, a),
		rel(purged, a),  // the purge is requested
		rel(deleted, a), // a soft deleted domain takes it
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPairs(t, "successes", res.Successes, rel(ready, b), rel(other, c), rel(deleted, a))
	wantFailed(t, res.Failed,
		failure{rel(ready, a), "domain_create_conflict"},
		failure{rel(ready, missingRegistry), "domain_create_not-found"},
		failure{rel(missingDomain, a), "domain_create_not-found"},
		failure{rel(purged, a), "domain_update_conflict"})
	e.wantRows(t, rel(ready, a), rel(ready, b), rel(other, c), rel(deleted, a))
}

func TestPartialBulkUnlinkRegistries(t *testing.T) {
	e := newEnv(t)
	ready, other, purged := e.create(t, "ready"), e.create(t, "other"), e.create(t, "purged")
	a, b := e.registry(t, "a"), e.registry(t, "b")
	e.seed(t, rel(ready, a), rel(ready, b), rel(other, a), rel(purged, a))
	e.setLife(t, purged.ID, lifePurged)
	missingRegistry := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	missingDomain := domain.Domain{ID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))}

	res, err := e.store.Registries().PartialBulkUnlink(e.admin, []domain.RegistryRelation{
		rel(other, a), // unlinked
		rel(other, b), // not related
		rel(ready, a), // unlinked
		rel(ready, missingRegistry),
		rel(missingDomain, a),
		rel(purged, a), // the purge is requested
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPairs(t, "successes", res.Successes, rel(other, a), rel(ready, a))
	wantFailed(t, res.Failed,
		failure{rel(other, b), "domain_purge_not-found"},
		failure{rel(ready, missingRegistry), "domain_purge_not-found"},
		failure{rel(missingDomain, a), "domain_purge_not-found"},
		failure{rel(purged, a), "domain_update_conflict"})
	e.wantRows(t, rel(ready, b), rel(purged, a))
}

// Both operations take the same input rules, fail a pair with a refused end and write one
// audit row per pair.
func TestPartialBulkRegistryRelations(t *testing.T) {
	for _, op := range relationOps() {
		t.Run(op.name+": a pair named twice, no pair and too many pairs are bad requests", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "d")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d, a), rel(d, b))
			before := len(e.audits(t))
			_, err := op.run(e, e.admin, []domain.RegistryRelation{rel(d, a), rel(d, b), rel(d, a)})
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			_, err = op.run(e, e.admin, nil)
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			many := make([]domain.RegistryRelation, domain.MaxBulkItems+1)
			for i := range many {
				many[i] = rel(d, a)
			}
			_, err = op.run(e, e.admin, many)
			wantCode(t, err, "domain_"+op.code+"_bad-request")
			e.wantRows(t, rel(d, a), rel(d, b))
			if got := len(e.audits(t)); got != before {
				t.Fatalf("audit rows = %d, want %d", got, before)
			}
		})
		t.Run(op.name+": a user without the permission has every pair in failed and changes nothing", func(t *testing.T) {
			e := newEnv(t)
			d1, d2 := e.create(t, "d1"), e.create(t, "d2")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d1, a))
			res, err := op.run(e, e.user, []domain.RegistryRelation{rel(d1, a), rel(d2, b)})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Successes) != 0 {
				t.Fatalf("successes = %v", res.Successes)
			}
			wantFailed(t, res.Failed,
				failure{rel(d1, a), "domain_" + op.code + "_forbidden"},
				failure{rel(d2, b), "domain_" + op.code + "_forbidden"})
			e.wantRows(t, rel(d1, a))
		})
		t.Run(op.name+": one audit row of the relation shape per pair, and a refusal is a denied row", func(t *testing.T) {
			e := newEnv(t)
			d := e.create(t, "d")
			a, b := e.registry(t, "a"), e.registry(t, "b")
			e.seed(t, rel(d, a))
			before := len(e.audits(t))
			// A pair that succeeds for the unlink and fails for the link, and the other way round.
			if _, err := op.run(e, e.admin, []domain.RegistryRelation{rel(d, a), rel(d, b)}); err != nil {
				t.Fatal(err)
			}
			rows := e.audits(t)[before:]
			if len(rows) != 2 {
				t.Fatalf("audit rows = %d, want 2", len(rows))
			}
			wantResults := []audit.Result{audit.Succeeded, audit.Failed}
			if op.name == "link" {
				wantResults = []audit.Result{audit.Failed, audit.Succeeded}
			}
			for i, r := range rows {
				if r.action != op.action || r.kind != "relation" || r.result != wantResults[i] || len(r.targets) != 0 {
					t.Fatalf("audit row %d = %+v, want result %v", i, r, wantResults[i])
				}
			}
			before = len(e.audits(t))
			if _, err := op.run(e, e.user, []domain.RegistryRelation{rel(d, a)}); err != nil {
				t.Fatal(err)
			}
			rows = e.audits(t)[before:]
			if len(rows) != 1 || rows[0].result != audit.Refused || rows[0].kind != "relation" || rows[0].action != op.action {
				t.Fatalf("audit rows = %+v, want one denied relation row", rows)
			}
		})
	}
}
