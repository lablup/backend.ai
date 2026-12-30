package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// shown is what a deployment shows of its ingress frontend.
type shown struct {
	open bool
	port int32
	url  string
}

func shownOf(d deployment.Deployment) shown {
	out := shown{open: d.OpenToPublic}
	if d.RoutePort != nil {
		out.port = *d.RoutePort
	}
	if d.URL != nil {
		out.url = *d.URL
	}
	return out
}

// The public setting, the route port and the address of a deployment are those of its ingress
// frontend, in every read.
func TestADeploymentShowsItsIngressFrontend(t *testing.T) {
	e := newEnv(t)
	chosen := int32(8001)
	web, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000, 8001}, port: &chosen})
	if err != nil {
		t.Fatal(err)
	}
	if got := (shownOf(web)); got != (shown{open: true, port: 8001}) {
		t.Fatalf("created = %+v", got)
	}
	bare, err := e.createOfPorts(t, portsOf{name: "bare"})
	if err != nil {
		t.Fatal(err)
	}
	// The columns are not read: they differ from the frontend here.
	e.exec(t, `UPDATE deployments SET open_to_public = true, route_port = 9000, url = 'https://column' WHERE id = $1`, bare.ID.UUID())
	e.exec(t, `UPDATE ingress_frontends SET url = 'https://web', state = 'applied' WHERE id = $1`, e.frontendID(t, web.ID))

	want := map[entity.DeploymentID]shown{web.ID: {open: true, port: 8001, url: "https://web"}, bare.ID: {}}
	check := func(read string, items ...deployment.Deployment) {
		t.Helper()
		if len(items) == 0 {
			t.Fatalf("%s: no deployment", read)
		}
		for _, d := range items {
			if got := shownOf(d); got != want[d.ID] {
				t.Errorf("%s %s = %+v, want %+v", read, d.Name, got, want[d.ID])
			}
		}
	}
	got, err := e.store.Get(e.admin, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("get", got)
	many, err := e.store.BulkGet(e.admin, []entity.DeploymentID{web.ID, bare.ID})
	if err != nil {
		t.Fatal(err)
	}
	check("bulk get", many.Successes...)
	page, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	check("search", page.Items...)

	// A frontend that moves and waits keeps its address; a releasing one has none.
	updated, err := e.store.Update(e.admin, web.ID, deployment.UpdateInput{OpenToPublic: patch.Set(false)})
	if err != nil {
		t.Fatal(err)
	}
	want[web.ID] = shown{port: 8001, url: "https://web"}
	check("update", updated)
	e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, web.ID))
	got, err = e.store.Get(e.admin, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	want[web.ID] = shown{}
	check("releasing", got)
}
