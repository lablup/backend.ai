package resourcegroupstore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// frontend gives a new session or deployment of the group an ingress frontend in the state. The rows the frontend
// does not need here are left out, so the foreign keys are off.
func (e *env) frontend(t *testing.T, kind entity.Type, group entity.ResourceGroupID, state string) {
	t.Helper()
	target, backend, ingress := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	row := `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
		VALUES ($1, 'd-' || gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), $2, 'ready', 'ready', now(), now(), 1)`
	app := (*string)(nil)
	if kind == (entity.SessionKind{}).Type() {
		row = `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, 's-' || gen_random_uuid(), 'interactive', 0, 1, $2, gen_random_uuid(), gen_random_uuid(), 'running', 'strict', '{}', 'running', now(), now())`
		name := "web"
		app = &name
	}
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`SET LOCAL session_replication_role = replica`, nil},
			{row, []any{target, group.UUID()}},
			{`INSERT INTO ingresses (id, entity_type, entity_id) VALUES ($1, $2, $3)`, []any{ingress, string(kind), target}},
			{`INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id) VALUES ($1, $2, $3, $4, $5)`,
				[]any{backend, string(kind), target, app, ingress}},
			{`INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state) VALUES ($1, gen_random_uuid(), 'app', 443, $2)`,
				[]any{ingress, state}},
		} {
			if _, err := tx.Exec(t.Context(), q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The routes of an address are looked for in the current cluster of its group, so the cluster
// stays while an address is left.
func TestTheClusterStaysWhileTheGroupHasIngressFrontends(t *testing.T) {
	e := newEnv(t)
	first, second := e.addCluster(t, "first"), e.addCluster(t, "second")
	create := func(name string, cluster *entity.ExecutionEnvironmentID) entity.ResourceGroupID {
		in := resourcegroup.CreateInput{Name: name, ExecutionEnvironmentID: cluster}
		if cluster != nil {
			in.NodeLabelValues = []string{name}
		}
		created, err := e.store.Create(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	session, deployment := create("session", &first), create("deployment", &first)
	free, unplaced := create("free", &first), create("unplaced", nil)
	e.frontend(t, entity.SessionKind{}.Type(), session, "releasing")
	e.frontend(t, entity.DeploymentKind{}.Type(), deployment, "pending")
	e.frontend(t, entity.DeploymentKind{}.Type(), unplaced, "applied")

	for name, c := range map[string]struct {
		group entity.ResourceGroupID
		in    resourcegroup.UpdateInput
	}{
		"moved with a releasing session address": {session, clusterInput(second, "a")},
		"cleared with a session address":         {session, resourcegroup.UpdateInput{ExecutionEnvironmentID: patch.Null[entity.ExecutionEnvironmentID]()}},
		"moved with a deployment address":        {deployment, clusterInput(second, "b")},
		"first cluster with an address":          {unplaced, clusterInput(second, "c")},
	} {
		if _, err := e.store.Update(e.admin, c.group, c.in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s: %v, want a conflict", name, err)
		}
	}
	e.wantCluster(t, session, &first, "session")

	description := "new"
	for name, c := range map[string]struct {
		group entity.ResourceGroupID
		in    resourcegroup.UpdateInput
	}{
		"the same cluster":            {session, resourcegroup.UpdateInput{ExecutionEnvironmentID: patch.Set(first)}},
		"another field":               {deployment, resourcegroup.UpdateInput{Description: patch.Set(description)}},
		"other values of the cluster": {deployment, resourcegroup.UpdateInput{NodeLabelValues: []string{"d"}}},
		"a group with no address":     {free, clusterInput(second, "e")},
	} {
		if _, err := e.store.Update(e.admin, c.group, c.in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
