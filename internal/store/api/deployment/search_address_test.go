package deploymentstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// addedFrontend is one more ingress frontend of a deployment: a backend of the port in the group,
// with the address.
type addedFrontend struct {
	port  int32
	group string
	url   string
}

func (e *env) addFrontend(t *testing.T, id entity.DeploymentID, f addedFrontend) uuid.UUID {
	t.Helper()
	return e.scan(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id),
		b AS (INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, $2::integer, id FROM i RETURNING ingress_id),
		n AS (SELECT uuid_generate_v7() AS id),
		g AS (SELECT id FROM ingress_gateway_groups WHERE name = $3),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT g.id, replace(n.id::text, '-', ''), n.id FROM g, n),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT g.id, 443, n.id FROM g, n)
		INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url, state)
		SELECT n.id, b.ingress_id, g.id, replace(n.id::text, '-', ''), 443, $4, 'applied' FROM b, n, g RETURNING id`,
		id.UUID(), f.port, f.group, f.url)
}

// The openToPublic and url filters hold on what a deployment shows of its ingress frontends, not
// on its columns.
func TestSearchFiltersByTheIngressFrontends(t *testing.T) {
	e := newEnv(t)
	create := func(name string, open bool, ports ...int32) entity.DeploymentID {
		t.Helper()
		d, err := e.createOfPorts(t, portsOf{name: name, open: open, ports: ports})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	address := func(id entity.DeploymentID, url string) {
		t.Helper()
		e.exec(t, `UPDATE ingress_frontends SET url = $2, state = 'applied' WHERE id = $1`, e.frontendID(t, id), url)
	}
	web := create("web", true, 8000, 8001)
	address(web, "https://web")
	e.addFrontend(t, web, addedFrontend{port: 8001, group: "default-authenticated", url: "https://web-second"})
	private := create("private", false, 8000)
	address(private, "https://private")
	released := create("released", true, 8000)
	address(released, "https://released")
	e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, released))
	// orphan is a public deployment of an earlier version with no frontend.
	orphan := create("orphan", false)
	e.exec(t, `UPDATE deployments SET open_to_public = true, url = 'https://column' WHERE id = $1`, orphan.UUID())

	is := func(v string) *query.StringFilter { return &query.StringFilter{Equals: &v} }
	has := func(v string) *query.StringFilter { return &query.StringFilter{Contains: &v} }
	all := []entity.DeploymentID{web, private, released, orphan}
	without := func(ids ...entity.DeploymentID) []entity.DeploymentID {
		return slices.DeleteFunc(slices.Clone(all), func(id entity.DeploymentID) bool { return slices.Contains(ids, id) })
	}
	for name, c := range map[string]struct {
		filter deployment.Filter
		want   []entity.DeploymentID
	}{
		"public":                  {deployment.Filter{OpenToPublic: new(true)}, []entity.DeploymentID{web, released}},
		"private":                 {deployment.Filter{OpenToPublic: new(false)}, []entity.DeploymentID{private, orphan}},
		"the first address":       {deployment.Filter{URL: is("https://web")}, []entity.DeploymentID{web}},
		"another address":         {deployment.Filter{URL: is("https://web-second")}, []entity.DeploymentID{web}},
		"two addresses once":      {deployment.Filter{URL: has("web")}, []entity.DeploymentID{web}},
		"the column":              {deployment.Filter{URL: is("https://column")}, nil},
		"a releasing address":     {deployment.Filter{URL: is("https://released")}, nil},
		"any address":             {deployment.Filter{URL: has("https")}, []entity.DeploymentID{web, private}},
		"not equals":              {deployment.Filter{URL: &query.StringFilter{NotEquals: new("https://web")}}, without(web)},
		"not equals another":      {deployment.Filter{URL: &query.StringFilter{NotEquals: new("https://web-second")}}, without(web)},
		"not contains":            {deployment.Filter{URL: &query.StringFilter{NotContains: new("https")}}, without(web, private)},
		"contains and not equals": {deployment.Filter{URL: &query.StringFilter{Contains: new("https"), NotEquals: new("https://web-second")}}, []entity.DeploymentID{private}},
		"not public": {deployment.Filter{Not: []deployment.Filter{{OpenToPublic: new(true)}}},
			[]entity.DeploymentID{private, orphan}},
		"address or private": {deployment.Filter{Or: []deployment.Filter{{URL: is("https://web")}, {OpenToPublic: new(false)}}},
			without(released)},
	} {
		res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: c.filter})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := map[entity.DeploymentID]int{}
		for _, d := range res.Items {
			got[d.ID]++
			if c.filter.OpenToPublic != nil && d.OpenToPublic != *c.filter.OpenToPublic {
				t.Errorf("%s: %s openToPublic = %v", name, d.Name, d.OpenToPublic)
			}
		}
		ok := res.Total == len(c.want) && len(res.Items) == len(c.want)
		for _, id := range c.want {
			ok = ok && got[id] == 1
		}
		if !ok {
			t.Errorf("%s: items = %v (total %d), want %v", name, got, res.Total, c.want)
		}
	}

	// A scope without the deployment answers none, whatever its address.
	other := deployment.Scope{Projects: []entity.ProjectID{entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))}}
	for scope, want := range map[*deployment.Scope]int{new(e.projectScope()): 1, &other: 0} {
		res, err := e.store.ScopedSearch(e.admin, *scope, deployment.SearchInput{Filter: deployment.Filter{URL: is("https://web")}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != want {
			t.Errorf("scoped search of %v = %d, want %d", scope.Projects, res.Total, want)
		}
	}
}
