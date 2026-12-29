package entitysharestore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// insertDeployment inserts a deployment in the project of the vfolder of the fixture, with its
// node in the permission graph.
func (f *fixture) insertDeployment(t *testing.T, state string) (dep, project entity.RuntimeID) {
	t.Helper()
	scan := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		if err := f.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	projectUUID := scan(`SELECT project_id FROM vfolders WHERE id = $1`, f.vfolder.UUID)
	profile := scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES (gen_random_uuid()::text, 'fifo', '{}') RETURNING id`)
	group := scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-'||left(gen_random_uuid()::text, 8), $1) RETURNING id`, profile)
	id := scan(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, open_to_public, state, state_changed_at, updated_at, terminated_at)
		SELECT gen_random_uuid()::text, p.domain_id, p.id, $2, $3, false, $4::text, now(), now(), CASE WHEN $4::text = 'terminated' THEN now() END FROM projects p WHERE p.id = $1
		RETURNING id`, projectUUID, group, f.sharer.UUID(), state)
	project = entity.NewID[entity.ProjectKind](projectUUID).Runtime()
	dep = entity.NewID[entity.DeploymentKind](id).Runtime()
	f.provision(t, project, dep)
	return dep, project
}

// provision adds the node of id in the project.
func (f *fixture) provision(t *testing.T, project, id entity.RuntimeID) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, project); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ownedDeployment inserts a deployment that a model deployment owns, and gives the recipient
// roles on both types.
func (f *fixture) ownedDeployment(t *testing.T) (dep, model entity.RuntimeID) {
	t.Helper()
	dep, project := f.insertDeployment(t, "ready")
	exec(t, f.pool, `UPDATE deployments SET managed_by = 'model_deployment' WHERE id = $1`, dep.UUID)
	exec(t, f.pool, `INSERT INTO model_deployments (id) VALUES ($1)`, dep.UUID)
	model = entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
	f.provision(t, project, model)
	for _, typ := range []entity.Type{dep.Type, model.Type} {
		for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
			grant(t, f.pool, f.recipient, role{f.personal, typ, p})
		}
	}
	return dep, model
}

// holds decides the permission of the recipient on the entity at the permission graph.
func (f *fixture) holds(t *testing.T, id entity.RuntimeID, p rbac.Permission) bool {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	op := rbac.SingleOp{Operation: rbac.Operation{EntityType: id.Type, Permission: p, ActionName: "use_deployment", CodeOperation: errcode.Read}}
	err = f.gate.Single(actorCtx(f.recipient, rbac.User), tx, op, id)
	if err != nil && !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("Single: %v", err)
	}
	return err == nil
}

func (f *fixture) offerCapped(target entity.RuntimeID, limit rbac.Permission) (entityshare.EntityShare, error) {
	return f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: target, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &limit,
	})
}

// A deployment a model deployment owns is shared as the model deployment: an accepted share
// gives its cap until it is taken back.
func TestAnOwnedDeploymentIsSharedAsItsModelDeployment(t *testing.T) {
	ends := map[string]func(*fixture, entity.EntityShareID) (entityshare.EntityShare, error){
		"revoke": func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), id)
		},
		"leave": func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Leave(actorCtx(f.recipient, rbac.User), id)
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dep, model := f.ownedDeployment(t)
			if _, err := f.offerCapped(dep, rbac.PermissionRead); !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("offer of an owned deployment = %v, want InvalidInput", err)
			}
			share, err := f.offerCapped(model, rbac.PermissionRead)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if f.holds(t, model, rbac.PermissionRead) {
				t.Fatal("a pending share gives a permission")
			}
			if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); err != nil {
				t.Fatal(err)
			}
			if !f.holds(t, model, rbac.PermissionRead) || f.holds(t, model, rbac.PermissionUpdate) {
				t.Fatal("the recipient does not hold the READ of the share")
			}
			got, err := end(f, share.ID)
			if err != nil || got.Target != model {
				t.Fatalf("%s = %+v, %v", name, got, err)
			}
			if f.holds(t, model, rbac.PermissionRead) || f.holds(t, dep, rbac.PermissionRead) {
				t.Fatal("access is left")
			}
		})
	}
}
