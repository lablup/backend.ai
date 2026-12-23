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
	workermodelmigration "github.com/lablup/backend.ai/internal/store/worker/modelmigration"
)

// unmigratedDeployment inserts a model deployment that is not migrated in the project of the
// vfolder of the fixture, and gives the recipient roles on both types.
func (f *fixture) unmigratedDeployment(t *testing.T) entity.RuntimeID {
	t.Helper()
	scan := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		if err := f.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	project := scan(`SELECT project_id FROM vfolders WHERE id = $1`, f.vfolder.UUID)
	profile := scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES (gen_random_uuid()::text, 'fifo', '{}') RETURNING id`)
	group := scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-'||left(gen_random_uuid()::text, 8), $1) RETURNING id`, profile)
	variant := scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES (gen_random_uuid()::text, '{}') RETURNING id`)
	id := scan(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, open_to_public, state, state_changed_at, updated_at)
		SELECT gen_random_uuid()::text, p.domain_id, p.id, $2, $3, false, 'ready', now(), now() FROM projects p WHERE p.id = $1
		RETURNING id`, project, group, f.sharer.UUID())
	exec(t, f.pool, `INSERT INTO deployment_revisions (deployment_id, revision_number, runtime_variant_id, termination_grace_period)
		VALUES ($1, 1, $2, 0)`, id, variant)
	projectID := entity.NewID[entity.ProjectKind](project).Runtime()
	dep := entity.NewID[entity.DeploymentKind](id).Runtime()
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, projectID); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, dep, []entity.RuntimeID{projectID})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []entity.Type{dep.Type, modeldeployment.Kind{}.Type()} {
		for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
			grant(t, f.pool, f.recipient, role{f.personal, typ, p})
		}
	}
	return dep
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

func (f *fixture) migrate(t *testing.T, dep entity.RuntimeID) entity.RuntimeID {
	t.Helper()
	store, err := workermodelmigration.New(f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := store.Migrate(t.Context(), entity.NewID[entity.DeploymentKind](dep.UUID)); err != nil || !done {
		t.Fatalf("Migrate = %v, %v", done, err)
	}
	return entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
}

func (f *fixture) offerOf(t *testing.T, target entity.RuntimeID) entityshare.EntityShare {
	t.Helper()
	read := rbac.PermissionRead
	got, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: target, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &read,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

// The shares of a deployment move with the migration: what was accepted stays held until it is
// taken back through the same share, and what was offered is accepted as a share of the model
// deployment.
func TestSharesMoveToTheModelDeployment(t *testing.T) {
	ends := map[string]func(*fixture, entity.EntityShareID) (entityshare.EntityShare, error){
		"revoke": func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), id)
		},
		"leave": func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Leave(actorCtx(f.recipient, rbac.User), id)
		},
	}
	for name, end := range ends {
		for _, acceptedBefore := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				dep := f.unmigratedDeployment(t)
				share := f.offerOf(t, dep)
				accept := func() {
					if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); err != nil {
						t.Fatal(err)
					}
				}
				if acceptedBefore {
					accept()
				}
				model := f.migrate(t, dep)
				if !acceptedBefore {
					if f.holds(t, model, rbac.PermissionRead) {
						t.Fatal("a pending share gives a permission")
					}
					accept()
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
}
