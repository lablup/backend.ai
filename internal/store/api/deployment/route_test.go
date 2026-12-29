package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func revisionOfPorts(image entity.ImageID, ports ...int32) deployment.RevisionInput {
	in := deployment.RevisionInput{ImageID: &image}
	for _, p := range ports {
		in.Ports = append(in.Ports, deployment.Port{Port: p, Protocol: deployment.PortHTTP})
	}
	return in
}

type portsOf struct {
	name  string
	port  *int32
	open  bool
	ports []int32
}

func (e *env) createOfPorts(t *testing.T, c portsOf) (deployment.Deployment, error) {
	t.Helper()
	return e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
		Name: c.name, OpenToPublic: &c.open, RoutePort: c.port, Revision: revisionOfPorts(e.image(t), c.ports...),
	})

}

func TestTheRoutePortIsOneOfThePortsOfTheActiveRevision(t *testing.T) {
	e := newEnv(t)
	chosen, missing := int32(8001), int32(9999)
	_, err := e.createOfPorts(t, portsOf{name: "missing", port: &missing, ports: []int32{8000, 8001}})
	wantKind(t, err, errcode.InvalidInput)
	_, err = e.createOfPorts(t, portsOf{name: "open", open: true})
	wantKind(t, err, errcode.InvalidInput)

	d, err := e.createOfPorts(t, portsOf{name: "web", port: &chosen, open: true, ports: []int32{8000, 8001}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, d.ID)
	if err != nil || got.RoutePort == nil || *got.RoutePort != chosen {
		t.Fatalf("get = %v %v", got.RoutePort, err)
	}
	page, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{})
	if err != nil || len(page.Items) != 1 || page.Items[0].RoutePort == nil || *page.Items[0].RoutePort != chosen {
		t.Fatalf("search = %+v %v", page.Items, err)
	}

	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{RoutePort: patch.Set(missing)})
	wantKind(t, err, errcode.InvalidInput)
	for _, in := range []patch.Value[int32]{patch.Null[int32](), patch.Set(chosen)} {
		if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{RoutePort: in}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND route_port = $2 AND route_changed_at IS NOT NULL`, d.ID.UUID(), chosen); n != 1 {
		t.Fatal("the change of the port is not recorded")
	}

	add := func(ports ...int32) deployment.RevisionID {
		rev, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: revisionOfPorts(e.image(t), ports...)})
		if err != nil {
			t.Fatal(err)
		}
		return rev.ID
	}
	activate := func(id deployment.RevisionID) error {
		_, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: d.ID, RevisionID: id})
		return err
	}
	wantKind(t, activate(add(8000)), errcode.Conflict)
	wantKind(t, activate(add()), errcode.Conflict)
	in := revisionOfPorts(e.image(t), 8000)
	in.Activate = true
	_, err = e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: in})
	wantKind(t, err, errcode.Conflict)
	if err := activate(add(8001)); err != nil {
		t.Fatalf("a revision with the chosen port: %v", err)
	}
}

// A model revision made before revisions held ports is activated and opened as it is, through
// the deployment API and the model deployment API.
func TestAModelRevisionWithNoPortYetIsOpenedAndActivated(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	added, err := e.store.AddModelRevision(e.admin, m.revisionInput(false), noFile())
	if err != nil {
		t.Fatal(err)
	}
	first := e.targetRevision(t, m.dep)
	e.exec(t, `DELETE FROM deployment_revision_ports WHERE deployment_revision_id IN
		(SELECT id FROM deployment_revisions WHERE deployment_id = $1)`, m.dep.UUID())
	// A revision of main names a runtime variant.
	e.exec(t, `UPDATE deployment_revisions SET runtime_variant_id = $2 WHERE deployment_id = $1`, m.dep.UUID(), e.variant)
	if _, err := e.store.Update(e.admin, m.dep, deployment.UpdateInput{OpenToPublic: patch.Set(true)}); err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = e.store.Update(e.admin, m.dep, deployment.UpdateInput{RoutePort: patch.Set(int32(8000))})
	wantKind(t, err, errcode.InvalidInput)
	if _, err := e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{ModelDeploymentID: m.id, RevisionID: added.ID}); err != nil {
		t.Fatalf("activate the model revision: %v", err)
	}
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: first}); err != nil {
		t.Fatalf("activate the revision: %v", err)
	}
}

// Opening or closing a deployment puts its route again; sending the value it has does not.
func TestAChangeOfOpenToPublicMarksTheRoute(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ open, marked bool }{{false, false}, {true, true}, {true, false}, {false, true}} {
		e.exec(t, `UPDATE deployments SET route_changed_at = NULL WHERE id = $1`, d.ID.UUID())
		if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(c.open)}); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND route_changed_at IS NOT NULL`, d.ID.UUID()); (n == 1) != c.marked {
			t.Errorf("open %v: marked %d, want %v", c.open, n, c.marked)
		}
	}
}
