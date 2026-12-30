package executionenvironmentstore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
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

// The routes of an address are looked for in the current namespace of the environment of its
// group, so the namespace stays while an address is left.
func TestTheNamespaceStaysWhileAGroupHasIngressFrontends(t *testing.T) {
	e := newEnv(t)
	environment := func(name string, kind entity.Type, state string) entity.ExecutionEnvironmentID {
		created, err := e.store.Create(e.admin, e.kubernetes(t, name))
		if err != nil {
			t.Fatal(err)
		}
		group := e.resourceGroup(t, name)
		if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET execution_environment_id = $1 WHERE id = $2`, created.ID.UUID(), group.UUID()); err != nil {
			t.Fatal(err)
		}
		if state != "" {
			e.frontend(t, kind, group, state)
		}
		return created.ID
	}
	session := environment("session", entity.SessionKind{}.Type(), "releasing")
	deployment := environment("deployment", entity.DeploymentKind{}.Type(), "pending")
	free := environment("free", "", "")

	moved, same, address := "other", "ns", "https://other.example.com"
	for name, id := range map[string]entity.ExecutionEnvironmentID{"session": session, "deployment": deployment} {
		if _, err := e.store.Update(e.admin, id, executionenvironment.UpdateInput{Namespace: &moved}); !errors.Is(err, errcode.Conflict) {
			t.Errorf("another namespace with a %s address: %v, want a conflict", name, err)
		}
		got, err := e.store.Get(e.admin, id)
		if err != nil || got.Namespace == nil || *got.Namespace != same {
			t.Errorf("%s: namespace = %v, %v, want it kept", name, got.Namespace, err)
		}
	}
	for name, c := range map[string]struct {
		id entity.ExecutionEnvironmentID
		in executionenvironment.UpdateInput
	}{
		"the same namespace":                {session, executionenvironment.UpdateInput{Namespace: &same, DataGID: patch.Set(int32(1000))}},
		"another field":                     {deployment, executionenvironment.UpdateInput{APIAddress: &address}},
		"another environment has addresses": {free, executionenvironment.UpdateInput{Namespace: &moved}},
	} {
		if _, err := e.store.Update(e.admin, c.id, c.in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
