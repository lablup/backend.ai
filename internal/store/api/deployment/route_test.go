package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// createOfPorts creates a deployment of a revision with ports. An open one and one with a port
// take their frontend from the list of a recipe, in the public group when open; the others have
// that of a create with no list.
func (e *env) createOfPorts(t *testing.T, c portsOf) (deployment.Deployment, error) {
	t.Helper()
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
		Name: c.name, Revision: revisionOfPorts(e.image(t), c.ports...),
	}
	if c.open || c.port != nil {
		purpose := "authenticated"
		if c.open {
			purpose = "public"
		}
		in.RecipeFrontends = []deployment.ComponentFrontend{{GroupID: e.defaultGroupOf(t, purpose), TargetPort: c.port}}
	}
	return e.store.Create(e.admin, in)
}

// The port of a frontend is read as the route port, and an activation needs it.
func TestAnActivationNeedsThePortOfTheFrontend(t *testing.T) {
	e := newEnv(t)
	chosen := int32(8001)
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
		t.Fatalf("a revision with the port of the frontend: %v", err)
	}
}

// A model revision made before revisions held ports is activated as it is, through the
// deployment API and the model deployment API.
func TestAModelRevisionWithNoPortYetIsActivated(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	added, err := e.store.AddModelRevision(e.admin, m.revisionInput(false), noFile())
	if err != nil {
		t.Fatal(err)
	}
	first := e.targetRevision(t, m.dep)
	e.exec(t, `DELETE FROM deployment_revision_ports WHERE deployment_revision_id IN
		(SELECT id FROM deployment_revisions WHERE deployment_id = $1)`, m.dep.UUID())
	if _, err := e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{ModelDeploymentID: m.id, RevisionID: added.ID}); err != nil {
		t.Fatalf("activate the model revision: %v", err)
	}
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: first}); err != nil {
		t.Fatalf("activate the revision: %v", err)
	}
}
