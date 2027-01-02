package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// A new revision of a replica of several containers is refused once the execution environment
// of the resource group is recorded to run one; a revision made before stays and activates.
func TestAReplicaOfSeveralContainersIsRefusedOnceTheEnvironmentIsRecorded(t *testing.T) {
	e := newEnv(t)
	environment := e.scan(t, `INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, "env"+suffix())
	e.exec(t, `UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, e.group, environment)
	image := e.image(t)
	revision := func(size int32) deployment.RevisionInput {
		in := revisionOfPorts(image)
		in.ClusterSize = &size
		return in
	}
	create := func(name string, size int32) (deployment.Deployment, error) {
		return e.store.Create(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: name, Revision: revision(size),
		})
	}
	d, err := create("before", 1)
	if err != nil {
		t.Fatal(err)
	}
	add := func(size int32) (deployment.Revision, error) {
		return e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: revision(size)})
	}
	made, err := add(2)
	if err != nil {
		t.Fatalf("a revision with nothing recorded: %v", err)
	}

	e.exec(t, `UPDATE execution_environments SET capabilities = '{"places_replicas": true}' WHERE id = $1`, environment)
	_, err = create("after", 2)
	wantKind(t, err, errcode.InvalidInput)
	_, err = add(2)
	wantKind(t, err, errcode.InvalidInput)
	if _, err := create("single", 1); err != nil {
		t.Errorf("a replica of one container: %v", err)
	}
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: d.ID, RevisionID: made.ID}); err != nil {
		t.Errorf("activating the revision made before: %v", err)
	}
}
