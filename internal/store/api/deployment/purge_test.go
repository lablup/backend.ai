package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// terminateNow is a deployment as the worker leaves a terminated one.
func (e *env) terminateNow(t *testing.T, id entity.DeploymentID) {
	t.Helper()
	e.exec(t, `UPDATE deployments SET desired_state = 'terminated', state = 'terminated', terminated_at = now() WHERE id = $1`, id.UUID())
}

// wantGone checks that neither entity of the id has a row or a graph node.
func (e *env) wantGone(t *testing.T, id entity.DeploymentID) {
	t.Helper()
	for _, sql := range []string{
		`SELECT count(*) FROM deployments WHERE id = $1`,
		`SELECT count(*) FROM model_deployments WHERE id = $1`,
		`SELECT count(*) FROM virtual_entities WHERE entity_id = $1 AND entity_type IN ('deployment', 'model_deployment')`,
	} {
		if n := e.count(t, sql, id.UUID()); n != 0 {
			t.Fatalf("%s = %d", sql, n)
		}
	}
}

func TestPurgeADeployment(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	e.provision(t, id.Runtime())
	e.replicaGroup(t, id, e.revision(t, id, 1))
	group := entity.NewID[entity.SessionGroupKind](e.scan(t, `SELECT session_group_id FROM replica_groups WHERE deployment_id = $1`, id.UUID()))
	e.provision(t, group.Runtime())
	// A backend with no frontend keeps its ingress and the node of it until the termination.
	ingress := e.scan(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id),
		b AS (INSERT INTO ingress_backends (entity_type, entity_id, ingress_id) SELECT entity_type, entity_id, id FROM i)
		INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'ingress', id FROM i RETURNING entity_id`, id.UUID())

	_, err := e.store.Purge(e.admin, id)
	wantKind(t, err, errcode.Conflict)
	e.exec(t, `UPDATE deployments SET desired_state = 'terminated', state = 'terminating' WHERE id = $1`, id.UUID())
	_, err = e.store.Purge(e.admin, id)
	wantKind(t, err, errcode.Conflict)
	if _, err := e.store.Get(e.admin, id); err != nil {
		t.Fatal(err)
	}

	if _, err := e.store.Terminate(e.admin, id, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	e.terminateNow(t, id)
	got, err := e.store.Purge(e.admin, id)
	if err != nil || got.ID != id || got.State != deployment.StateTerminated {
		t.Fatalf("purge = %+v, %v", got, err)
	}
	e.wantGone(t, id)
	if n := e.count(t, `SELECT (SELECT count(*) FROM session_groups WHERE id = $1) + (SELECT count(*) FROM virtual_entities WHERE entity_id = $1)`, group.UUID()); n != 0 {
		t.Fatalf("%d rows of the session group", n)
	}
	if n := e.count(t, `SELECT (SELECT count(*) FROM ingresses WHERE id = $1) + (SELECT count(*) FROM virtual_entities WHERE entity_id = $1)`, ingress); n != 0 {
		t.Fatalf("%d rows of the ingress", n)
	}
	_, err = e.store.Get(e.admin, id)
	wantKind(t, err, errcode.NotFound)
	_, err = e.store.Purge(e.admin, id)
	wantKind(t, err, errcode.NotFound)
}

func TestPurgeADeploymentOfAReplicaGroupWithoutASessionGroup(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	other := e.insert(t, fixture{name: "api"})
	e.provision(t, id.Runtime())
	group := e.replicaGroup(t, id, e.revision(t, id, 1))
	kept := e.replicaGroup(t, other, e.revision(t, other, 1))
	e.exec(t, `UPDATE replica_groups SET session_group_id = NULL WHERE id = $1`, group)
	e.terminateNow(t, id)

	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, id)
	if n := e.count(t, `SELECT count(*) FROM session_groups s JOIN replica_groups g ON g.session_group_id = s.id WHERE g.id = $1`, kept); n != 1 {
		t.Fatalf("%d session groups of the other deployment, want 1", n)
	}
}

func TestPurgeADeploymentOfADeploymentGroup(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", nil)), nil)
	id := e.insert(t, fixture{name: "db"})
	e.provision(t, id.Runtime())
	e.deployComponent(t, group.ID, "db", id)
	e.terminateNow(t, id)

	for _, state := range []deployment.DeploymentGroupState{
		deployment.DeploymentGroupCreating, deployment.DeploymentGroupReady, deployment.DeploymentGroupFailed, deployment.DeploymentGroupTerminating,
	} {
		e.setGroupState(t, group.ID, state)
		_, err := e.store.Purge(e.admin, id)
		wantKind(t, err, errcode.Conflict)
	}
	e.setGroupState(t, group.ID, deployment.DeploymentGroupTerminated)
	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, id)
}

func TestPurgeNeedsTheHardDeleteOfTheOwner(t *testing.T) {
	e := newEnv(t)
	store, records := e.audited(t)
	s := e.ownedSetup(t)
	e.terminateNow(t, s.generic)
	e.terminateNow(t, s.owned)

	softDelete := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionSoftDelete})
	_, err := store.Purge(softDelete, s.generic)
	records.refused(t, err)
	_, err = store.Purge(softDelete, s.owned)
	records.refused(t, err)

	if _, err := store.Purge(e.projectUser(t, deployment.Type()), s.generic); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, s.generic)
	if _, err := store.Purge(e.projectUser(t, deployment.Type()), s.owned); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, s.owned)
}

func TestPurgeAModelDeploymentThroughTheDeploymentAPI(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	_, err := e.store.Purge(e.admin, m.dep)
	wantKind(t, err, errcode.Conflict)

	if _, err := e.store.Terminate(e.admin, m.dep, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	e.terminateNow(t, m.dep)
	e.closeAddresses(t, m.dep)
	if _, err := e.store.Purge(e.admin, m.dep); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, m.dep)
}

// A mark of a replica group an environment runs holds the purge off until the worker has deleted
// the group from the environment.
func TestPurgeWaitsForTheReplicaGroupsOfTheEnvironment(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	e.provision(t, id.Runtime())
	group := e.replicaGroup(t, id, e.revision(t, id, 1))
	e.exec(t, `UPDATE replica_groups SET session_group_id = NULL WHERE id = $1`, group)
	e.terminateNow(t, id)
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id) VALUES ('replica_group_runtime', $1::text, 'replica_group', $2)`,
		group.String(), group)

	_, err := e.store.Purge(e.admin, id)
	wantKind(t, err, errcode.Conflict)
	e.exec(t, `DELETE FROM runtime_objects WHERE external_kind = 'replica_group_runtime'`)
	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Fatal(err)
	}
	e.wantGone(t, id)
}

func TestPurgeWaitsForTheUsageOfItsReplicas(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	e.provision(t, id.Runtime())
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	e.exec(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, runtime_id, started_at, terminated_at)
		VALUES ($1, $2, $3, 'terminated', now(), 'a', now() - interval '1 hour', now())`, id.UUID(), group, revision)
	e.terminateNow(t, id)

	_, err := e.store.Purge(e.admin, id)
	wantKind(t, err, errcode.Conflict)
	e.exec(t, `UPDATE replicas SET last_observed_at = terminated_at WHERE deployment_id = $1`, id.UUID())
	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Fatal(err)
	}
}
