package deploymentstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// imagePreset is a revision preset of the variant of the env with the image.
func (e *env) imagePreset(t *testing.T, image entity.ImageID) entity.DeploymentPresetID {
	t.Helper()
	id := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts)
		VALUES ($1, $2, 1, $3, '{}') RETURNING id`, e.variant, "ip"+suffix(), image.UUID())
	return entity.NewID[entity.DeploymentPresetKind](id)
}

// presetInput is modelInput whose revision takes the image of a preset. The image and the
// folder are in the project.
func (e *env) presetInput(t *testing.T) deployment.CreateInput {
	t.Helper()
	in := e.modelInput(t)
	image := *in.Revision.ImageID
	preset := e.imagePreset(t, image)
	in.Revision = deployment.RevisionInput{PresetID: &preset, ModelMount: in.Revision.ModelMount}
	e.provisionIn(t, in.Revision.ModelMount.VFolderID.Runtime(), in.ProjectID.Runtime())
	e.provisionIn(t, image.Runtime(), in.ProjectID.Runtime())
	return in
}

// presetUser is a user that may create and update deployments, model deployments and
// deployment groups and read folders in the project, with the grants of extra.
func (e *env) presetUser(t *testing.T, extra ...entity.Type) context.Context {
	t.Helper()
	grant := func(on entity.Type, p rbac.Permission) roleGrant {
		return roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: e.project, On: on, Perm: p}
	}
	grants := []roleGrant{grant(entity.VFolderKind{}.Type(), rbac.PermissionRead)}
	for _, typ := range []entity.Type{deployment.Type(), modeldeployment.Kind{}.Type(), deploymentgroup.Kind{}.Type()} {
		grants = append(grants, grant(typ, rbac.PermissionCreate), grant(typ, rbac.PermissionUpdate))
	}
	for _, typ := range extra {
		grants = append(grants, grant(typ, rbac.PermissionRead))
	}
	user := e.newUser(t)
	// What a user creates is in the scope of the user too.
	e.provision(t, entity.NewID[entity.UserKind](user).Runtime())
	return e.userWithRole(t, user, grants...)
}

func (e *env) revisionRows(t *testing.T) int {
	t.Helper()
	return e.count(t, `SELECT (SELECT count(*) FROM deployments) + (SELECT count(*) FROM model_deployments)
		+ (SELECT count(*) FROM deployment_revisions) + (SELECT count(*) FROM model_revisions)`)
}

func TestARevisionWithTheImageOfAPresetNeedsTheReadOfIt(t *testing.T) {
	e := newEnv(t)
	store, records := e.audited(t)
	in := e.presetInput(t)
	existing, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	add := deployment.AddRevisionInput{DeploymentID: entity.NewID[entity.DeploymentKind](existing.ID.UUID()), Revision: in.Revision}
	addModel := deployment.AddModelRevisionInput{ModelDeploymentID: existing.ID, Revision: in.Revision}
	in.Name = "second"
	rows := e.revisionRows(t)

	denied := e.presetUser(t)
	_, err = store.Create(denied, in, noFile())
	records.refused(t, err)
	_, err = store.CreateModel(denied, in, noFile())
	records.refused(t, err)
	_, err = store.AddRevision(denied, add, noFile())
	records.refused(t, err)
	_, err = store.AddModelRevision(denied, addModel, noFile())
	records.refused(t, err)
	_, err = store.ModelFileRequest(denied, in)
	wantKind(t, err, errcode.Forbidden)
	_, err = store.RevisionFileRequest(denied, add)
	wantKind(t, err, errcode.Forbidden)
	_, err = store.ModelRevisionFileRequest(denied, addModel)
	wantKind(t, err, errcode.Forbidden)
	if n := e.revisionRows(t); n != rows {
		t.Fatalf("%d rows, want %d", n, rows)
	}

	reader := e.presetUser(t, entity.ImageKind{}.Type())
	if _, err := store.Create(reader, in, noFile()); err != nil {
		t.Fatal(err)
	}
	in.Name = "third"
	if _, err := store.CreateModel(reader, in, noFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddRevision(reader, add, noFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelRevision(reader, addModel, noFile()); err != nil {
		t.Fatal(err)
	}
}

func TestARequestImageNeedsNoReadOfThePresetImage(t *testing.T) {
	e := newEnv(t)
	in := e.presetInput(t)
	// The image of this preset is in no scope of the user.
	preset := e.imagePreset(t, e.image(t))
	named := e.image(t)
	e.provisionIn(t, named.Runtime(), in.ProjectID.Runtime())
	in.Revision.PresetID, in.Revision.ImageID = &preset, &named

	user := e.presetUser(t, entity.ImageKind{}.Type())
	if _, err := e.store.CreateModel(user, in, noFile()); err != nil {
		t.Fatal(err)
	}
}

func TestADeploymentGroupNeedsTheReadOfThePresetImage(t *testing.T) {
	e := newEnv(t)
	store, records := e.audited(t)
	in := e.presetInput(t)
	component := func(name string) deployment.DeploymentGroupComponentInput {
		create := in
		create.Name = name
		return deployment.DeploymentGroupComponentInput{Name: name, Kind: deployment.ComponentModelDeployment, Create: create}
	}
	denied := e.presetUser(t)
	create := e.groupOf(t, "svc", component("first"))
	_, err := store.CreateDeploymentGroup(denied, create, modelFiles("first"))
	records.refused(t, err)
	_, err = store.DeploymentGroupFileRequests(denied, create)
	wantKind(t, err, errcode.Forbidden)
	if n := e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}

	reader := e.presetUser(t, entity.ImageKind{}.Type())
	made, err := store.CreateDeploymentGroup(reader, create, modelFiles("first"))
	if err != nil {
		t.Fatal(err)
	}
	e.setGroupState(t, made.ID, deployment.DeploymentGroupReady)
	add := deployment.AddDeploymentGroupComponentInput{GroupID: made.ID, Component: component("second")}
	rows := e.groupRows(t)
	_, err = store.AddDeploymentGroupComponent(denied, add, noFile())
	records.refused(t, err)
	_, err = store.DeploymentGroupComponentFileRequest(denied, add)
	wantKind(t, err, errcode.Forbidden)
	if n := e.groupRows(t); n != rows {
		t.Fatalf("%d rows, want %d", n, rows)
	}
	if _, err := store.AddDeploymentGroupComponent(reader, add, noFile()); err != nil {
		t.Fatal(err)
	}
}

// The write waits for the project row, which the test holds while it changes the image of the
// preset, so the permission was decided on the image before the change.
func TestAPresetImageChangedAfterTheCheckIsNotStored(t *testing.T) {
	e := newEnv(t)
	in := e.presetInput(t)
	other := e.image(t)
	hold, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(t.Context()) }()
	if _, err := hold.Exec(t.Context(), `SELECT id FROM projects WHERE id = $1 FOR UPDATE`, e.project); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := e.store.CreateModel(e.admin, in, noFile())
		done <- err
	}()
	const waiting = `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`
	deadline := time.After(30 * time.Second)
	for e.count(t, waiting) == 0 {
		select {
		case err := <-done:
			t.Fatalf("the write did not wait: %v", err)
		case <-deadline:
			t.Fatal("the write does not reach the project row")
		case <-time.After(10 * time.Millisecond):
		}
	}
	const change = `UPDATE deployment_revision_presets SET image_id = $2 WHERE id = $1`
	if _, err := hold.Exec(t.Context(), change, in.Revision.PresetID.UUID(), other.UUID()); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantKind(t, <-done, errcode.Conflict)
	if n := e.revisionRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}
}
