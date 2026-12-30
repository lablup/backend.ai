package projectstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The list of the deployments of a project shows and filters what their ingress frontends say,
// not their columns.
func TestSearchDeploymentsShowsTheIngressFrontends(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	projectID := e.project(t, d)
	p := entity.NewID[entity.ProjectKind](projectID)
	owner, _ := e.user(t, d)
	scan := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	profile := scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+suffix())
	group := scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+suffix(), profile)
	// The columns of both say public at an address of their own.
	insert := func(name string) uuid.UUID {
		return scan(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at,
			replica_count, open_to_public, route_port, url, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, true, 9000, 'https://column', now()) RETURNING id`, name, d.UUID(), projectID, group, owner)
	}
	web := insert("web")
	insert("bare")
	scan(`WITH v AS (INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('deployment', $1) ON CONFLICT DO NOTHING),
		i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id),
		b AS (INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, 8000, id FROM i RETURNING ingress_id),
		n AS (SELECT uuid_generate_v7() AS id),
		g AS (SELECT id FROM ingress_gateway_groups WHERE name = 'default-public'),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT g.id, replace(n.id::text, '-', ''), n.id FROM g, n),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT g.id, 443, n.id FROM g, n)
		INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url, state)
		SELECT n.id, b.ingress_id, g.id, replace(n.id::text, '-', ''), 443, 'https://web', 'applied' FROM b, n, g RETURNING id`, web)
	ctx := e.actorOfProject(t, d, projectID, "deployment")

	search := func(f deployment.Filter) ([]string, int) {
		t.Helper()
		res, err := e.s.SearchDeployments(ctx, p, deployment.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, it := range res.Items {
			names = append(names, it.Name)
			port, url := int32(0), ""
			if it.RoutePort != nil {
				port = *it.RoutePort
			}
			if it.URL != nil {
				url = *it.URL
			}
			if open := it.Name == "web"; it.OpenToPublic != open || (port == 8000) != open || (url == "https://web") != open {
				t.Errorf("%s = %v, %d, %q", it.Name, it.OpenToPublic, port, url)
			}
		}
		slices.Sort(names)
		return names, res.Total
	}
	for name, c := range map[string]struct {
		filter deployment.Filter
		want   []string
	}{
		"all":          {deployment.Filter{}, []string{"bare", "web"}},
		"public":       {deployment.Filter{OpenToPublic: new(true)}, []string{"web"}},
		"private":      {deployment.Filter{OpenToPublic: new(false)}, []string{"bare"}},
		"address":      {deployment.Filter{URL: &query.StringFilter{Equals: new("https://web")}}, []string{"web"}},
		"not address":  {deployment.Filter{URL: &query.StringFilter{NotEquals: new("https://web")}}, []string{"bare"}},
		"column value": {deployment.Filter{URL: &query.StringFilter{Equals: new("https://column")}}, []string{}},
	} {
		if got, total := search(c.filter); !slices.Equal(got, c.want) || total != len(c.want) {
			t.Errorf("%s: deployments = %v (total %d), want %v", name, got, total, c.want)
		}
	}
}
