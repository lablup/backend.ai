package entitysharestore_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/modelmigration"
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

// migrateInTx migrates the deployment in a transaction of its own.
func (f *fixture) migrateInTx(t *testing.T, dep entity.RuntimeID) (done bool, err error) {
	model := entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
	err = pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		done, err = modelmigration.New(graph.New()).Migrate(t.Context(), tx, model)
		return err
	})
	return done, err
}

func (f *fixture) migrate(t *testing.T, dep entity.RuntimeID) entity.RuntimeID {
	t.Helper()
	if done, err := f.migrateInTx(t, dep); err != nil || !done {
		t.Fatalf("Migrate = %v, %v", done, err)
	}
	return entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
}

func (f *fixture) offerOf(t *testing.T, target entity.RuntimeID) entityshare.EntityShare {
	t.Helper()
	read := rbac.PermissionRead
	got, err := f.offerCapped(target, read)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

func (f *fixture) offerCapped(target entity.RuntimeID, limit rbac.Permission) (entityshare.EntityShare, error) {
	return f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: target, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &limit,
	})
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

// overlap is one action on a share of a deployment that runs while the deployment is migrated.
type overlap struct {
	// offered is the cap of the share made before; zero makes none.
	offered  rbac.Permission
	accepted bool
	act      func(f *fixture, dep entity.RuntimeID, share entity.EntityShareID) error
	// hold selects, FOR UPDATE, a row the action writes after it locked what a migration
	// locks. It takes the id of the deployment and that of the recipient's personal project.
	hold func(dep, personal uuid.UUID) (string, uuid.UUID)
	// read and update are what the recipient holds when the action commits first.
	read, update bool
	// refused is set for an offer, which a migrated deployment does not take; read and update
	// are then late.
	refused              bool
	lateRead, lateUpdate bool
}

func lendOf(dep, _ uuid.UUID) (string, uuid.UUID) {
	return `SELECT em.id FROM entity_memberships em JOIN virtual_entities v ON v.id = em.member_entity_id
		WHERE v.entity_type = 'deployment' AND v.entity_id = $1 AND em.capped FOR UPDATE OF em`, dep
}

func overlaps() map[string]overlap {
	read, both := rbac.PermissionRead, rbac.PermissionRead|rbac.PermissionUpdate
	answer := func(do func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error)) func(*fixture, entity.RuntimeID, entity.EntityShareID) error {
		return func(f *fixture, _ entity.RuntimeID, id entity.EntityShareID) error {
			_, err := do(f, id)
			return err
		}
	}
	offer := func(limit rbac.Permission) func(*fixture, entity.RuntimeID, entity.EntityShareID) error {
		return func(f *fixture, dep entity.RuntimeID, _ entity.EntityShareID) error {
			_, err := f.offerCapped(dep, limit)
			return err
		}
	}
	return map[string]overlap{
		"revoke": {offered: read, accepted: true, hold: lendOf, act: answer(func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), id)
		})},
		"leave": {offered: read, accepted: true, hold: lendOf, act: answer(func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Leave(actorCtx(f.recipient, rbac.User), id)
		})},
		"accept": {offered: read, read: true, lateRead: true, act: answer(func(f *fixture, id entity.EntityShareID) (entityshare.EntityShare, error) {
			return f.store.Accept(actorCtx(f.recipient, rbac.User), id)
		}), hold: func(_, personal uuid.UUID) (string, uuid.UUID) {
			return `SELECT id FROM virtual_entities WHERE entity_type = 'project' AND entity_id = $1 FOR UPDATE`, personal
		}},
		"cap reduction": {offered: both, accepted: true, hold: lendOf, act: offer(read), read: true, refused: true, lateRead: true, lateUpdate: true},
		"new offer": {act: offer(read), refused: true, hold: func(dep, _ uuid.UUID) (string, uuid.UUID) {
			return `SELECT id FROM virtual_entities WHERE entity_type = 'deployment' AND entity_id = $1 FOR UPDATE`, dep
		}},
	}
}

// waitForLocks waits until n transactions of the database wait for a lock.
func (f *fixture) waitForLocks(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var got int
		err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d transactions wait for a lock, want %d", got, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *fixture) prepare(t *testing.T, o overlap) (entity.RuntimeID, entity.EntityShareID) {
	t.Helper()
	dep := f.unmigratedDeployment(t)
	var share entity.EntityShareID
	if o.offered == 0 {
		return dep, share
	}
	got, err := f.offerCapped(dep, o.offered)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if o.accepted {
		if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), got.ID); err != nil {
			t.Fatal(err)
		}
	}
	return dep, got.ID
}

func (f *fixture) wantAfterMigration(t *testing.T, dep entity.RuntimeID, read, update bool) {
	t.Helper()
	model := entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
	if got, gotUpdate := f.holds(t, model, rbac.PermissionRead), f.holds(t, model, rbac.PermissionUpdate); got != read || gotUpdate != update {
		t.Fatalf("read, update = %v, %v, want %v, %v", got, gotUpdate, read, update)
	}
	var left int
	err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_shares WHERE target_entity_type = 'deployment' AND target_entity_id = $1`, dep.UUID).Scan(&left)
	if err != nil || left != 0 {
		t.Fatalf("shares left on the deployment = %d, %v", left, err)
	}
}

// The action locks first and commits while the migration waits for it.
func TestAShareActionUnderWayIsMigratedAsCommitted(t *testing.T) {
	for name, o := range overlaps() {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dep, share := f.prepare(t, o)
			var wg sync.WaitGroup
			var actErr, migrateErr error
			func() {
				defer wg.Wait()
				hold, err := f.pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = hold.Rollback(t.Context()) }()
				query, id := o.hold(dep.UUID, f.personal.UUID)
				if _, err := hold.Exec(t.Context(), query, id); err != nil {
					t.Fatal(err)
				}
				wg.Go(func() { actErr = o.act(f, dep, share) })
				f.waitForLocks(t, 1)
				wg.Go(func() { _, migrateErr = f.migrateInTx(t, dep) })
				f.waitForLocks(t, 2)
			}()
			if actErr != nil || migrateErr != nil {
				t.Fatalf("action = %v, migration = %v", actErr, migrateErr)
			}
			f.wantAfterMigration(t, dep, o.read, o.update)
		})
	}
}

// The migration locks first and the action waits for its commit.
func TestAShareActionDuringAMigrationSeesTheMovedShare(t *testing.T) {
	for name, o := range overlaps() {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dep, share := f.prepare(t, o)
			var wg sync.WaitGroup
			var actErr error
			func() {
				defer wg.Wait()
				tx, err := f.pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(t.Context()) }()
				model := entity.NewID[modeldeployment.Kind](dep.UUID).Runtime()
				if done, err := modelmigration.New(graph.New()).Migrate(t.Context(), tx, model); err != nil || !done {
					t.Fatalf("Migrate = %v, %v", done, err)
				}
				wg.Go(func() { actErr = o.act(f, dep, share) })
				f.waitForLocks(t, 1)
				if err := tx.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
			}()
			read, update := o.read, o.update
			if o.refused {
				read, update = o.lateRead, o.lateUpdate
				if !errors.Is(actErr, errcode.InvalidInput) {
					t.Fatalf("offer of a migrated deployment = %v, want InvalidInput", actErr)
				}
			} else if actErr != nil {
				t.Fatal(actErr)
			}
			f.wantAfterMigration(t, dep, read, update)
		})
	}
}
