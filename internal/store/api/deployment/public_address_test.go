package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// The public setting, the route port and the address of a deployment are those of its ingress gateway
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

// A deployment with no ingress frontend is private with no chosen port to every write, as it is
// read, whatever its columns keep.
func TestADeploymentWithNoFrontendIsPrivateToTheWrites(t *testing.T) {
	// orphan is a deployment with no frontend whose columns keep it public, on port when it is
	// not nil, serving a revision with an HTTP port.
	orphan := func(t *testing.T, port *int32) (*env, entity.DeploymentID) {
		e := newEnv(t)
		d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
		if err != nil {
			t.Fatal(err)
		}
		e.exec(t, `DELETE FROM ingress_frontends`)
		e.exec(t, `UPDATE deployments SET open_to_public = true, route_port = $2 WHERE id = $1`, d.ID.UUID(), port)
		e.serve(t, d.ID, e.targetRevision(t, d.ID).UUID())
		return e, d.ID
	}
	// gone is a port that no revision of the orphan has.
	gone := int32(9000)
	private := func(t *testing.T, e *env, id entity.DeploymentID) {
		t.Helper()
		if got := e.frontends(t, id); got != "authenticated:first" {
			t.Errorf("frontends = %q", got)
		}
	}
	for _, c := range []struct {
		name string
		port *int32
	}{{name: "no chosen port"}, {name: "a port that is gone", port: &gone}} {
		t.Run("add and activate with "+c.name, func(t *testing.T) {
			e, id := orphan(t, c.port)
			in := revisionOfPorts(e.image(t), 8000)
			in.Activate = true
			if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: id, Revision: in}); err != nil {
				t.Fatal(err)
			}
			private(t, e, id)
		})
		t.Run("activate with "+c.name, func(t *testing.T) {
			e, id := orphan(t, c.port)
			rev, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: id, Revision: revisionOfPorts(e.image(t), 8000)})
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: id, RevisionID: rev.ID})
			if err != nil {
				t.Fatal(err)
			}
			if shownOf(got) != (shown{}) {
				t.Errorf("activated = %+v", shownOf(got))
			}
			private(t, e, id)
		})
	}
	t.Run("open to the public", func(t *testing.T) {
		e, id := orphan(t, &gone)
		_, err := e.store.Update(e.admin, id, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
		wantKind(t, err, errcode.Conflict)
		if got := e.frontends(t, id); got != "" {
			t.Errorf("frontends = %q", got)
		}
	})
}

// A rollout and the return to the served revision keep the public setting of the frontend.
func TestARolloutAndItsReturnKeepThePublicSetting(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	served := e.targetRevision(t, d.ID)
	e.serve(t, d.ID, served.UUID())
	// The column is not read.
	e.exec(t, `UPDATE deployments SET open_to_public = false WHERE id = $1`, d.ID.UUID())
	next, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: revisionOfPorts(e.image(t), 8000)})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []deployment.RevisionID{next.ID, served} {
		got, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: d.ID, RevisionID: id})
		if err != nil {
			t.Fatal(err)
		}
		if shownOf(got) != (shown{open: true}) || e.frontends(t, d.ID) != "public:first" {
			t.Fatalf("activated = %+v, frontends = %q", shownOf(got), e.frontends(t, d.ID))
		}
	}
}

// An update wakes the worker when it changes what the frontend says, whatever the column keeps.
func TestUpdateWakesTheWorkerForARouteTheFrontendChanges(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE deployments SET open_to_public = false WHERE id = $1`, d.ID.UUID())
	woken := e.wake.n.Load()
	if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(false)}); err != nil {
		t.Fatal(err)
	}
	if got := e.wake.n.Load() - woken; got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// The answers of a termination and of a purge show the ingress frontend too.
func TestTerminateAndPurgeShowTheIngressFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE ingress_frontends SET url = 'https://web', state = 'applied'`)
	e.exec(t, `UPDATE deployments SET open_to_public = false`)
	want := shown{open: true, url: "https://web"}
	terminated, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got := shownOf(terminated); got != want {
		t.Errorf("terminate = %+v", got)
	}
	e.terminateNow(t, d.ID)
	purged, err := e.store.Purge(e.admin, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := shownOf(purged); got != want {
		t.Errorf("purge = %+v", got)
	}
}
