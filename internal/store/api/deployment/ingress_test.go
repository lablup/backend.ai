package deploymentstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// frontends is the frontends of the deployment as purpose:port of the backend.
func (e *env) frontends(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	var out string
	err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.purpose || ':' || coalesce(b.port::text, 'first'), ',' ORDER BY f.id), '')
		FROM ingress_backends b
		JOIN ingress_frontends f ON f.ingress_backend_id = b.id
		JOIN ingress_groups g ON g.id = f.ingress_group_id
		WHERE b.entity_type = 'deployment' AND b.entity_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) frontendID(t *testing.T, id entity.DeploymentID) uuid.UUID {
	t.Helper()
	return e.scan(t, `SELECT f.id FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_backend_id = b.id
		WHERE b.entity_id = $1`, id.UUID())
}

func TestCreateMakesTheIngressFrontend(t *testing.T) {
	e := newEnv(t)
	chosen := int32(8001)
	for _, c := range []struct {
		of   portsOf
		want string
	}{
		{portsOf{name: "public", open: true, ports: []int32{8000}}, "public:first"},
		{portsOf{name: "private", ports: []int32{8000, 8001}, port: &chosen}, "authenticated:8001"},
		{portsOf{name: "no-port"}, ""},
	} {
		d, err := e.createOfPorts(t, c.of)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.frontends(t, d.ID); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.of.name, got, c.want)
		}
	}
}

// A port that is not HTTP makes no frontend and is not opened to the public.
func TestARoutePortThatIsNotHTTP(t *testing.T) {
	e := newEnv(t)
	image := e.image(t)
	tcp := deployment.RevisionInput{ImageID: &image, Ports: []deployment.Port{
		{Port: 5900, Protocol: deployment.PortTCP}, {Port: 8000, Protocol: deployment.PortHTTP}}}
	create := func(name string, open bool, port *int32) (deployment.Deployment, error) {
		return e.store.Create(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: name, OpenToPublic: &open, RoutePort: port, Revision: tcp,
		})
	}
	_, err := create("open", true, nil)
	wantKind(t, err, errcode.InvalidInput)
	d, err := create("closed", false, nil)
	if err != nil || e.frontends(t, d.ID) != "" {
		t.Fatalf("create = %v, frontends = %q", err, e.frontends(t, d.ID))
	}
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
	wantKind(t, err, errcode.InvalidInput)
	// Choosing the HTTP port makes the frontend, which then stays on an HTTP port.
	if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{RoutePort: patch.Set(int32(8000))}); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, d.ID); got != "authenticated:8000" {
		t.Fatalf("frontends = %q", got)
	}
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{RoutePort: patch.Set(int32(5900))})
	wantKind(t, err, errcode.InvalidInput)
}

// A change of the public setting moves the frontend to the other default group, and its tokens
// stay.
func TestOpenToPublicMovesTheFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	frontend := e.frontendID(t, d.ID)
	e.exec(t, `INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
		VALUES ($1, sha256('token'), now() + interval '1 hour')`, frontend)
	for _, c := range []struct {
		open bool
		want string
	}{{false, "authenticated:first"}, {true, "public:first"}} {
		if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(c.open)}); err != nil {
			t.Fatal(err)
		}
		if got := e.frontends(t, d.ID); got != c.want || e.frontendID(t, d.ID) != frontend {
			t.Fatalf("open %v: frontends = %q", c.open, got)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_access_tokens WHERE ingress_frontend_id = $1`, frontend); n != 1 {
		t.Fatalf("tokens = %d", n)
	}
	e.exec(t, `UPDATE deployments SET state = 'terminated', desired_state = 'terminated', terminated_at = now() WHERE id = $1`, d.ID.UUID())
	if _, err := e.store.Purge(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT (SELECT count(*) FROM ingress_backends) + (SELECT count(*) FROM ingress_frontends)`); n != 0 {
		t.Fatalf("rows of the ingress after a purge = %d", n)
	}
}

// A domain or a project that may not use the default group of the setting takes no deployment
// with an HTTP port.
func TestAGroupTheProjectMayNotUse(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `DELETE FROM entity_ingress_group_relations r USING ingress_groups g
		WHERE g.id = r.ingress_group_id AND g.purpose = 'public' AND r.entity_type = 'project'`)
	_, err := e.createOfPorts(t, portsOf{name: "open", open: true, ports: []int32{8000}})
	wantKind(t, err, errcode.InvalidInput)
	d, err := e.createOfPorts(t, portsOf{name: "closed", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
	wantKind(t, err, errcode.InvalidInput)
	if got := e.frontends(t, d.ID); got != "authenticated:first" {
		t.Fatalf("frontends = %q", got)
	}
	in := e.world().GroupOf(t, "group", e.world().PlainComponent(t, "web", []int32{8000}))
	open := true
	in.Components[0].Create.OpenToPublic = &open
	_, err = e.store.CreateDeploymentGroup(e.admin, in, nil)
	wantKind(t, err, errcode.InvalidInput)
}

// The first revision with an HTTP port that a deployment activates makes its frontend, and a
// deployment with one takes no revision that it cannot send to.
func TestActivationMakesTheFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	in := revisionOfPorts(e.image(t), 8000)
	in.Activate = true
	if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: in}); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, d.ID); got != "authenticated:first" {
		t.Fatalf("frontends = %q", got)
	}
	rev, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: revisionOfPorts(e.image(t))})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: d.ID, RevisionID: rev.ID})
	wantKind(t, err, errcode.Conflict)

	other, err := e.createOfPorts(t, portsOf{name: "later"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: other.ID, Revision: revisionOfPorts(e.image(t), 8000)})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, other.ID); got != "" {
		t.Fatalf("frontends before the activation = %q", got)
	}
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: other.ID, RevisionID: next.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, other.ID); got != "authenticated:first" {
		t.Fatalf("frontends = %q", got)
	}
}
