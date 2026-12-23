package deploymentstore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	workermodelmigration "github.com/lablup/backend.ai/internal/store/worker/modelmigration"
	modelmigrationjob "github.com/lablup/backend.ai/internal/worker/modelmigration"
)

type stoppedClock struct{}

func (stoppedClock) Now() time.Time                       { return time.Unix(0, 0) }
func (stoppedClock) After(time.Duration) <-chan time.Time { return nil }

// unmigratedModel is a model deployment as main leaves it: a deployment with no owner whose
// first revision names a model and whose second names none.
type unmigratedModel struct {
	dep           entity.DeploymentID
	id            modeldeployment.ModelDeploymentID
	first, second deployment.RevisionID
}

func (e *env) unmigratedModel(t *testing.T) unmigratedModel {
	t.Helper()
	in := e.modelInput(t)
	in.Name = "unmigrated-" + suffix()
	in.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "MODE"), Value: "fast"}}
	in.Revision.Environ = []byte(`{"A":"1"}`)
	got, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	var first deployment.RevisionID
	if got.TargetRevisionID != nil {
		first = entity.NewFieldID[deployment.RevisionKind](*got.TargetRevisionID)
	}
	slot := e.scan(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count')
		ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`)
	e.exec(t, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		VALUES ($1, $2, 2) ON CONFLICT DO NOTHING`, first.UUID(), slot)
	second := entity.NewFieldID[deployment.RevisionKind](e.revision(t, got.ID, 2))
	return unmigratedModel{dep: got.ID, id: entity.NewID[modeldeployment.Kind](got.ID.UUID()), first: first, second: second}
}

func (e *env) wantMigrated(t *testing.T, id entity.DeploymentID, want bool) {
	t.Helper()
	n := e.count(t, `SELECT count(*) FROM deployments d JOIN model_deployments m ON m.id = d.id
		WHERE d.id = $1 AND d.managed_by = 'model_deployment'`, id.UUID())
	if (n == 1) != want {
		t.Fatalf("migrated = %v, want %v", n == 1, want)
	}
}

func (e *env) migrationStore(t *testing.T) *workermodelmigration.Store {
	t.Helper()
	store, err := workermodelmigration.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func (e *env) runMigrationJob(t *testing.T) {
	t.Helper()
	job, err := modelmigrationjob.New(e.migrationStore(t), modelmigrationjob.Options{Batch: 1}, stoppedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) text(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var out string
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// served is every row that decides what a deployment serves and who calls it. The owner is the
// one column a migration writes.
func (e *env) served(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	return e.text(t, `SELECT jsonb_build_array(
		(SELECT to_jsonb(d) - 'managed_by' FROM deployments d WHERE d.id = $1),
		(SELECT jsonb_agg(to_jsonb(v) ORDER BY v.id) FROM deployment_revisions v WHERE v.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(g) ORDER BY g.id) FROM replica_groups g WHERE g.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY p.id) FROM replicas p WHERE p.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id) FROM deployment_access_tokens a WHERE a.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM deployment_auto_scaling_rules r WHERE r.deployment_id = $1))::text`, id.UUID())
}

func (e *env) modelRows(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	return e.text(t, `SELECT jsonb_build_array(
		(SELECT to_jsonb(m) FROM model_deployments m WHERE m.id = $1),
		(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM model_revisions r WHERE r.model_deployment_id = $1))::text`, id.UUID())
}

func TestTheJobMigratesAModelDeploymentOnce(t *testing.T) {
	e := newEnv(t)
	m := e.unmigratedModel(t)
	general := e.insert(t, fixture{name: "general"})
	e.revision(t, general, 1)
	if _, err := e.store.CreateToken(e.admin, m.dep, deployment.AccessTokenInput{}); err != nil {
		t.Fatal(err)
	}
	preset := e.scan(t, `INSERT INTO metric_presets (name, metric_name, query_template, filter_labels, group_labels, target_type)
		VALUES ($1, 'm', 'avg(m{${{labels}}}) by (${{group_by}})', '{}', '{}', 'session') RETURNING id`, "mp"+suffix())
	minimum := "0.5"
	rule := deployment.RuleInput{MetricPresetID: entity.NewID[entity.MetricPresetKind](preset), StepSize: 1, CooldownSeconds: 60, MinThreshold: &minimum}
	if _, err := e.store.CreateRule(e.admin, m.dep, rule); err != nil {
		t.Fatal(err)
	}
	served, woke := e.served(t, m.dep), e.wake.n.Load()

	e.runMigrationJob(t)

	e.wantMigrated(t, m.dep, true)
	e.wantMigrated(t, general, false)
	if got := e.served(t, m.dep); got != served || e.wake.n.Load() != woke {
		t.Fatalf("the migration changed what is served\n got %s\nwant %s", got, served)
	}
	if _, err := e.store.GetModel(e.admin, m.id); err != nil {
		t.Fatal(err)
	}
	if res, err := e.store.BulkGetModel(e.admin, []modeldeployment.ModelDeploymentID{m.id}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("bulk = %+v, %v", res, err)
	}
	page, err := e.store.SearchModelRevisions(e.admin, m.id, query.Page{}, query.Skip{})
	if err != nil || page.Total != 2 {
		t.Fatalf("model revisions = %+v, %v", page, err)
	}
	same := e.count(t, `SELECT count(*) FROM deployment_revisions v
		JOIN model_revisions r ON r.deployment_revision_id = v.id AND r.model_deployment_id = v.deployment_id
		WHERE v.deployment_id = $1 AND ROW(r.revision_number, r.created_at, r.image_id, r.cluster_mode, r.cluster_size, r.resource_opts,
			r.environ, r.model_vfolder_id, r.model_mount_destination, r.model_mount_subpath, r.model_mount_permission,
			r.runtime_variant_id, r.model_definition_path, r.model_definition_override, r.revision_preset_id)
		IS NOT DISTINCT FROM ROW(v.revision_number, v.created_at, v.image_id, v.cluster_mode, v.cluster_size, v.resource_opts,
			v.environ, v.model_vfolder_id, v.model_mount_destination, v.model_mount_subpath, v.model_mount_permission,
			v.runtime_variant_id, v.model_definition_path, COALESCE(v.model_definition_override, v.model_definition), v.revision_preset_id)`,
		m.dep.UUID())
	if same != 2 {
		t.Fatalf("model revisions with the values of their revision = %d", same)
	}
	for what, sql := range map[string]string{
		"slots": `SELECT (SELECT count(*) FROM model_revision_resource_slots s JOIN model_revisions r ON r.id = s.model_revision_id WHERE r.model_deployment_id = $1)
			- (SELECT count(*) FROM deployment_revision_resource_slots s JOIN deployment_revisions v ON v.id = s.deployment_revision_id WHERE v.deployment_id = $1)`,
		"mounts": `SELECT (SELECT count(*) FROM model_revision_mounts s JOIN model_revisions r ON r.id = s.model_revision_id WHERE r.model_deployment_id = $1)
			- (SELECT count(*) FROM deployment_revision_mounts s JOIN deployment_revisions v ON v.id = s.deployment_revision_id WHERE v.deployment_id = $1)`,
		"preset values": `SELECT (SELECT count(*) FROM model_revision_preset_values s JOIN model_revisions r ON r.id = s.model_revision_id WHERE r.model_deployment_id = $1)
			- (SELECT count(*) FROM deployment_revision_runtime_variant_preset_values s JOIN deployment_revisions v ON v.id = s.deployment_revision_id WHERE v.deployment_id = $1)`,
	} {
		if n := e.count(t, sql, m.dep.UUID()); n != 0 {
			t.Errorf("%s differ by %d", what, n)
		}
	}

	rows := e.modelRows(t, m.dep)
	e.runMigrationJob(t)
	if got := e.modelRows(t, m.dep); got != rows {
		t.Fatalf("a second run changed the model deployment\n got %s\nwant %s", got, rows)
	}
}

func TestWhoHeldTheDeploymentHoldsTheModelDeployment(t *testing.T) {
	e := newEnv(t)
	m := e.unmigratedModel(t)
	model := modeldeployment.Kind{}.Type()
	// The roles hold the same bits of both types, as the migration of the permissions leaves them.
	userScoped := func(userID entity.UserID) context.Context {
		var grants []roleGrant
		for _, typ := range []entity.Type{deployment.Type(), model} {
			for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
				grants = append(grants, roleGrant{ScopeType: entity.UserKind{}.Type(), ScopeID: userID.UUID(), On: typ, Perm: p})
			}
		}
		return e.userWithRole(t, userID.UUID(), grants...)
	}
	byRole := e.projectUser(t, deployment.Type(), model)
	byOwner := userScoped(entity.NewID[entity.UserKind](e.user))
	recipient := entity.NewID[entity.UserKind](e.newUser(t))
	e.provision(t, recipient.Runtime())
	byShare := userScoped(recipient)
	membership := e.scan(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT sc.id, m.id, true FROM virtual_entities AS sc, virtual_entities AS m
		WHERE sc.entity_type = 'user' AND sc.entity_id = $1 AND m.entity_type = 'deployment' AND m.entity_id = $2
		RETURNING id`, recipient.UUID(), m.dep.UUID())
	e.exec(t, `INSERT INTO entity_membership_caps (membership_id, permission, all_fields) VALUES ($1, $2, true)`, membership, int16(rbac.PermissionRead))
	e.exec(t, `INSERT INTO entity_shares (sharer_user_id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status)
		VALUES ($1, 'user', $2, 'deployment', $3, $4, 'accepted')`, e.user, recipient.UUID(), m.dep.UUID(), int16(rbac.PermissionRead))
	users := map[string]context.Context{"role": byRole, "owner": byOwner, "share": byShare}
	for name, user := range users {
		if _, err := e.store.Get(user, m.dep); err != nil {
			t.Fatalf("%s before: %v", name, err)
		}
	}

	e.runMigrationJob(t)

	for name, user := range users {
		if _, err := e.store.GetModel(user, m.id); err != nil {
			t.Fatalf("%s after: %v", name, err)
		}
		_, err := e.store.UpdateModel(user, m.id, deployment.ModelUpdateInput{RevisionHistoryLimit: patch.Set(int32(5))})
		if name == "share" {
			wantKind(t, err, errcode.Forbidden)
		} else if err != nil {
			t.Fatalf("%s update: %v", name, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM entity_shares WHERE target_entity_type = 'model_deployment' AND target_entity_id = $1
		AND recipient_entity_id = $2 AND status = 'accepted'`, m.dep.UUID(), recipient.UUID()); n != 1 {
		t.Fatalf("shares of the model deployment = %d", n)
	}
}

// writesThatMigrate are the writes of the deployment API that migrate a model deployment first.
func (e *env) writesThatMigrate(t *testing.T) map[string]func(context.Context, unmigratedModel) error {
	t.Helper()
	image, folder := e.image(t), e.modelFolder(t)
	in := e.revisionInput(t, image, folder)
	return map[string]func(context.Context, unmigratedModel) error{
		"add revision": func(ctx context.Context, m unmigratedModel) error {
			_, err := e.store.AddRevision(ctx, deployment.AddRevisionInput{DeploymentID: m.dep, Revision: in}, noFile())
			return err
		},
		"activate": func(ctx context.Context, m unmigratedModel) error {
			_, err := e.store.ActivateRevision(ctx, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: m.second})
			return err
		},
		"terminate": func(ctx context.Context, m unmigratedModel) error {
			_, err := e.store.Terminate(ctx, m.dep, deployment.TerminateInput{})
			return err
		},
		"bulk terminate": func(ctx context.Context, m unmigratedModel) error {
			res, err := e.store.PartialBulkTerminate(ctx, deployment.BulkTerminateInput{IDs: []entity.DeploymentID{m.dep}})
			if err == nil && len(res.Failed) > 0 {
				return res.Failed[0].Err
			}
			return err
		},
	}
}

func TestAWriteOfTheDeploymentAPIMigratesFirst(t *testing.T) {
	e := newEnv(t)
	reader := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionRead})
	for name, write := range e.writesThatMigrate(t) {
		t.Run(name, func(t *testing.T) {
			m := e.unmigratedModel(t)
			wantKind(t, write(reader, m), errcode.Forbidden)
			e.wantMigrated(t, m.dep, false)
			if err := write(e.admin, m); err != nil {
				t.Fatal(err)
			}
			e.wantMigrated(t, m.dep, true)
			want := 2
			if name == "add revision" {
				want = 3
			}
			if n := e.count(t, `SELECT count(*) FROM model_revisions WHERE model_deployment_id = $1`, m.dep.UUID()); n != want {
				t.Fatalf("model revisions = %d, want %d", n, want)
			}
		})
	}
}

func TestAGeneralDeploymentIsNotMigrated(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "general"})
	current := e.revision(t, id, 1)
	next := e.revision(t, id, 2)
	group := e.replicaGroup(t, id, current)
	e.exec(t, `UPDATE deployments SET primary_replica_group_id = $2, target_revision_id = $3 WHERE id = $1`, id.UUID(), group, current)
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: id, RevisionID: entity.NewFieldID[deployment.RevisionKind](next)}); err != nil {
		t.Fatal(err)
	}
	e.runMigrationJob(t)
	if _, err := e.store.Terminate(e.admin, id, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	e.wantMigrated(t, id, false)
}

func TestTheJobAndTheAPIMigrateOnce(t *testing.T) {
	e := newEnv(t)
	m := e.unmigratedModel(t)
	store := e.migrationStore(t)
	image, folder := e.image(t), e.modelFolder(t)
	in := deployment.AddRevisionInput{DeploymentID: m.dep, Revision: e.revisionInput(t, image, folder)}
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range 4 {
		wg.Go(func() { _, errs[i] = store.Migrate(t.Context(), m.dep) })
	}
	wg.Go(func() { _, errs[4] = e.store.AddRevision(e.admin, in, noFile()) })
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	e.wantMigrated(t, m.dep, true)
	if n := e.count(t, `SELECT count(*) FROM model_revisions WHERE model_deployment_id = $1`, m.dep.UUID()); n != 3 {
		t.Fatalf("model revisions = %d, want 3", n)
	}
}
