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

	// A frontend that moves and waits keeps its address, and is open to the public while the
	// previous address is. A releasing one has no address and is open until that is closed.
	updated, err := e.store.Update(e.admin, web.ID, deployment.UpdateInput{OpenToPublic: patch.Set(false)})
	if err != nil {
		t.Fatal(err)
	}
	want[web.ID] = shown{open: true, port: 8001, url: "https://web"}
	check("update", updated)
	e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, web.ID))
	got, err = e.store.Get(e.admin, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	want[web.ID] = shown{open: true}
	check("releasing", got)
}

// A deployment with no ingress frontend is private with no chosen port to every write, as it is
// read.
func TestADeploymentWithNoFrontendIsPrivateToTheWrites(t *testing.T) {
	// orphan is a deployment with no frontend, serving a revision with an HTTP port.
	orphan := func(t *testing.T) (*env, entity.DeploymentID) {
		e := newEnv(t)
		d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
		if err != nil {
			t.Fatal(err)
		}
		e.exec(t, `DELETE FROM ingress_frontends`)
		e.serve(t, d.ID, e.targetRevision(t, d.ID).UUID())
		return e, d.ID
	}
	private := func(t *testing.T, e *env, id entity.DeploymentID) {
		t.Helper()
		if got := e.frontends(t, id); got != "authenticated:first" {
			t.Errorf("frontends = %q", got)
		}
	}
	t.Run("add and activate", func(t *testing.T) {
		e, id := orphan(t)
		in := revisionOfPorts(e.image(t), 8000)
		in.Activate = true
		if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: id, Revision: in}); err != nil {
			t.Fatal(err)
		}
		private(t, e, id)
	})
	t.Run("activate", func(t *testing.T) {
		e, id := orphan(t)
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
	t.Run("open to the public", func(t *testing.T) {
		e, id := orphan(t)
		_, err := e.store.Update(e.admin, id, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
		wantKind(t, err, errcode.Conflict)
		if got := e.frontends(t, id); got != "" {
			t.Errorf("frontends = %q", got)
		}
	})
	t.Run("close and clear the port", func(t *testing.T) {
		e, id := orphan(t)
		got, err := e.store.Update(e.admin, id, deployment.UpdateInput{OpenToPublic: patch.Set(false), RoutePort: patch.Null[int32]()})
		if err != nil {
			t.Fatal(err)
		}
		if shownOf(got) != (shown{}) || e.frontends(t, id) != "" {
			t.Errorf("updated = %+v, frontends = %q", shownOf(got), e.frontends(t, id))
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

// An update wakes the worker when it changes what the frontend says.
func TestUpdateWakesTheWorkerForARouteTheFrontendChanges(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	woken := e.wake.n.Load()
	if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(false)}); err != nil {
		t.Fatal(err)
	}
	if got := e.wake.n.Load() - woken; got != 1 {
		t.Fatalf("notifications = %d, want 1", got)
	}
}

// The answers of a termination and of a purge show the ingress frontend left.
func TestTerminateAndPurgeShowTheIngressFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE ingress_frontends SET url = 'https://web', state = 'applied'`)
	// The termination releases the frontend: its URL is not shown, and after the close neither is
	// the setting.
	terminated, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got := shownOf(terminated); got != (shown{open: true}) {
		t.Errorf("terminate = %+v", got)
	}
	e.terminateNow(t, d.ID)
	e.closeAddresses(t, d.ID)
	purged, err := e.store.Purge(e.admin, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := shownOf(purged); got != (shown{}) {
		t.Errorf("purge = %+v", got)
	}
}

// openToPublic stays true while the previous public address of a moved frontend is open, in a
// read and in the filters, and the writes start from the current group.
func TestOpenToPublicWhileAPreviousPublicAddressIsOpen(t *testing.T) {
	e := newEnv(t)
	// create makes a deployment, records an address when applied and moves it to the other group.
	create := func(name string, open, applied bool) entity.DeploymentID {
		t.Helper()
		d, err := e.createOfPorts(t, portsOf{name: name, open: open, ports: []int32{8000}})
		if err != nil {
			t.Fatal(err)
		}
		if applied {
			e.exec(t, `UPDATE ingress_frontends SET url = 'https://' || $2::text, state = 'applied' WHERE id = $1`, e.frontendID(t, d.ID), name)
		}
		if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(!open)}); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	moved := create("moved", true, true)
	unapplied := create("unapplied", true, false)
	opened := create("opened", false, true)
	check := func(when string, want map[entity.DeploymentID]bool) {
		t.Helper()
		for id, open := range want {
			got, err := e.store.Get(e.admin, id)
			if err != nil || got.OpenToPublic != open {
				t.Errorf("%s: openToPublic of %s = %v, %v; want %v", when, got.Name, got.OpenToPublic, err, open)
			}
		}
		for name, f := range map[string]struct {
			filter deployment.Filter
			open   bool
		}{
			"true":      {deployment.Filter{OpenToPublic: new(true)}, true},
			"false":     {deployment.Filter{OpenToPublic: new(false)}, false},
			"not true":  {deployment.Filter{Not: []deployment.Filter{{OpenToPublic: new(true)}}}, false},
			"not false": {deployment.Filter{Not: []deployment.Filter{{OpenToPublic: new(false)}}}, true},
		} {
			res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: f.filter})
			if err != nil {
				t.Fatal(err)
			}
			found := map[entity.DeploymentID]bool{}
			for _, d := range res.Items {
				found[d.ID] = true
			}
			total := 0
			for id, open := range want {
				if open == f.open {
					total++
				}
				if found[id] != (open == f.open) {
					t.Errorf("%s: filter %s holds %v = %v", when, name, id, found[id])
				}
			}
			if res.Total != total {
				t.Errorf("%s: filter %s total = %d, want %d", when, name, res.Total, total)
			}
		}
	}
	check("moved", map[entity.DeploymentID]bool{moved: true, unapplied: false, opened: true})

	e.exec(t, `UPDATE ingress_frontends SET previous_ingress_gateway_group_id = NULL, previous_subdomain = NULL, previous_port = NULL
		WHERE id = $1`, e.frontendID(t, moved))
	check("closed", map[entity.DeploymentID]bool{moved: false, unapplied: false, opened: true})

	// Opening a deployment whose previous public address is open moves its frontend back.
	back := create("back", true, true)
	if _, err := e.store.Update(e.admin, back, deployment.UpdateInput{OpenToPublic: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, back); got != "public:first" {
		t.Errorf("frontends = %q, want the frontend back in the public group", got)
	}
}
