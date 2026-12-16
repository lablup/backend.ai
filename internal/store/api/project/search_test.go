package projectstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// A not operator on a column that may be NULL returns the rows with NULL in it.
func TestSearchNotOperatorsKeepTheNullRows(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := newDomain(t, pool)
	policy := "pp" + suffix()
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	for _, description := range []any{nil, "documented"} {
		_, err := pool.Exec(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy, description)
			VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3, $4)`, d.UUID(), suffix(), policy, description)
		if err != nil {
			t.Fatal(err)
		}
	}
	other := uuid.Must(uuid.NewV7())
	text := "nothing"
	for name, f := range map[string]project.Filter{
		"description notEquals": {Description: &query.StringFilter{NotEquals: &text}},
		"description notIn":     {Description: &query.StringFilter{NotIn: []string{text}}},
		"creator notEquals":     {CreatorID: &query.UUIDFilter{NotEquals: &other}},
		"creator notIn":         {CreatorID: &query.UUIDFilter{NotIn: []uuid.UUID{other}}},
		"storage profile not":   {StorageProfileID: &query.UUIDFilter{NotEquals: &other}},
	} {
		f.DomainID = &query.UUIDFilter{Equals: ptr(d.UUID())}
		res, err := s.GlobalSearch(adminCtx(), project.SearchInput{Filter: f})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Items) != 2 {
			t.Errorf("%s: %d projects, want 2 with the NULL rows", name, len(res.Items))
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestOrdersUseAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, orders := projectstore.SpecOf(s)
	// The order by name has no (name, id) index yet.
	delete(orders, project.OrderName)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestDeploymentOrdersUseAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, orders := projectstore.DeploymentSpecOf(s)
	// The descending order by terminated_at (terminated_at DESC NULLS LAST, id DESC) has no
	// index: the (terminated_at, id) index serves the ascending order only.
	delete(orders, deployment.OrderTerminatedAt)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
