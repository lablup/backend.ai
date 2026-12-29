package deploymentstore_test

import (
	"context"
	"strings"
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

// unmigratedModel is a model deployment that is not migrated: a deployment with no owner whose
// first revision names a model and has ports, whose second names none, and whose third is a
// revision of main that names a runtime variant and has no ports yet.
type unmigratedModel struct {
	dep                  entity.DeploymentID
	id                   modeldeployment.ModelDeploymentID
	first, second, third deployment.RevisionID
}

func (e *env) unmigratedModel(t *testing.T) unmigratedModel {
	t.Helper()
	in := e.modelInput(t)
	in.Name = "unmigrated-" + suffix()
	folder := in.Revision.ModelMount.VFolderID
	in.Revision = deployment.RevisionInput{ImageID: in.Revision.ImageID, Environ: []byte(`{"A":"1"}`)}
	got := e.oldModel(t, in, folder)
	var first deployment.RevisionID
	if got.TargetRevisionID != nil {
		first = entity.NewFieldID[deployment.RevisionKind](*got.TargetRevisionID)
	}
	e.exec(t, `INSERT INTO deployment_revision_runtime_variant_preset_values (deployment_revision_id, runtime_variant_preset_id, preset_target, key, value, value_type)
		VALUES ($1, $2, 'env', 'MODE', 'fast', 'str')`, first.UUID(), e.preset(t, "env", "MODE").UUID())
	slot := e.scan(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count')
		ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`)
	e.exec(t, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		VALUES ($1, $2, 2) ON CONFLICT DO NOTHING`, first.UUID(), slot)
	second := entity.NewFieldID[deployment.RevisionKind](e.revision(t, got.ID, 2))
	third := entity.NewFieldID[deployment.RevisionKind](e.revision(t, got.ID, 3))
	e.exec(t, `UPDATE deployment_revisions SET runtime_variant_id = $2 WHERE id = $1`, third.UUID(), e.variant)
	return unmigratedModel{dep: got.ID, id: entity.NewID[modeldeployment.Kind](got.ID.UUID()), first: first, second: second, third: third}
}

// oldModel creates the deployment of in, which names no model, and gives its revision the model
// columns a model deployment that is not migrated has.
func (e *env) oldModel(t *testing.T, in deployment.CreateInput, folder entity.VFolderID) deployment.Deployment {
	t.Helper()
	got, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE deployment_revisions SET runtime_variant_id = $2, model_vfolder_id = $3 WHERE deployment_id = $1`,
		got.ID.UUID(), e.variant, folder.UUID())
	return got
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
	group := e.scan(t, `SELECT primary_replica_group_id FROM deployments WHERE id = $1`, m.dep.UUID())
	e.exec(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
		VALUES ($1, $2, $3, 'running', now(), 'active')`, m.dep.UUID(), group, m.first.UUID())
	recipe := e.scan(t, `INSERT INTO recipes (name, kind, scope_type) VALUES ($1, 'model_deployment', 'public') RETURNING id`, "r"+suffix())
	recipeRevision := e.scan(t, `INSERT INTO recipe_revisions (recipe_id, number) VALUES ($1, 1) RETURNING id`, recipe)
	configuration := e.scan(t, `INSERT INTO recipe_configurations (revision_id, name, rank, device_condition) VALUES ($1, 'c', 1, 'cpu') RETURNING id`, recipeRevision)
	e.exec(t, `UPDATE deployment_revisions SET recipe_revision_id = $2, recipe_configuration_id = $3, recipe_changed_fields = '{environ}' WHERE id = $1`,
		m.first.UUID(), recipeRevision, configuration)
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
	if err != nil || page.Total != 3 {
		t.Fatalf("model revisions = %+v, %v", page, err)
	}
	same := e.count(t, `SELECT count(*) FROM deployment_revisions v
		JOIN model_revisions r ON r.deployment_revision_id = v.id AND r.model_deployment_id = v.deployment_id
		WHERE v.deployment_id = $1 AND ROW(r.revision_number, r.created_at, r.image_id, r.cluster_mode, r.cluster_size, r.resource_opts,
			r.environ, r.model_vfolder_id, r.model_mount_destination, r.model_mount_subpath, r.model_mount_permission,
			r.runtime_variant_id, r.model_definition_path, r.model_definition_override, r.revision_preset_id)
		IS NOT DISTINCT FROM ROW(v.revision_number, v.created_at, v.image_id, v.cluster_mode, v.cluster_size, v.resource_opts,
			v.environ, v.model_vfolder_id, v.model_mount_destination, v.model_mount_subpath, v.model_mount_permission,
			v.runtime_variant_id, v.model_definition_path, COALESCE(v.model_definition_override, v.model_definition), v.revision_preset_id)
		AND ROW(r.recipe_revision_id, r.recipe_configuration_id, r.recipe_changed_fields)
		IS NOT DISTINCT FROM ROW(v.recipe_revision_id, v.recipe_configuration_id, v.recipe_changed_fields)`,
		m.dep.UUID())
	if same != 3 {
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
	users := map[string]context.Context{"role": byRole, "owner": byOwner}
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
		if _, err := e.store.UpdateModel(user, m.id, deployment.ModelUpdateInput{RevisionHistoryLimit: patch.Set(int32(5))}); err != nil {
			t.Fatalf("%s update: %v", name, err)
		}
	}
}

// A revision of main that has no ports yet is activated right after the migration, before the
// ports are filled (BEP-1104), through both APIs.
func TestAMigratedRevisionWithNoPortYetIsActivated(t *testing.T) {
	e := newEnv(t)
	m := e.unmigratedModel(t)
	e.runMigrationJob(t)
	third := e.scan(t, `SELECT id FROM model_revisions WHERE deployment_revision_id = $1`, m.third.UUID())
	if _, err := e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{
		ModelDeploymentID: m.id, RevisionID: entity.NewFieldID[deployment.ModelRevisionKind](third),
	}); err != nil {
		t.Fatal(err)
	}
	if got := e.targetRevision(t, m.dep); got != m.third {
		t.Fatalf("target = %v", got)
	}
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: m.first}); err != nil {
		t.Fatal(err)
	}
}

// writesThatMigrate are the writes of the deployment API that migrate a model deployment first.
func (e *env) writesThatMigrate(t *testing.T) map[string]func(context.Context, unmigratedModel) error {
	t.Helper()
	return map[string]func(context.Context, unmigratedModel) error{
		"activate": func(ctx context.Context, m unmigratedModel) error {
			_, err := e.store.ActivateRevision(ctx, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: m.third})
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
			if n := e.count(t, `SELECT count(*) FROM model_revisions WHERE model_deployment_id = $1`, m.dep.UUID()); n != 3 {
				t.Fatalf("model revisions = %d, want 3", n)
			}
		})
	}
}

func TestARevisionOfTheDeploymentAPIOnANotMigratedModelDeploymentIsAConflict(t *testing.T) {
	e := newEnv(t)
	m := e.unmigratedModel(t)
	image := e.image(t)
	state := func() string {
		return e.served(t, m.dep) + e.modelRows(t, m.dep) + e.text(t, `SELECT count(*)::text FROM transition_history`)
	}
	before := state()
	for _, activate := range []bool{true, false} {
		_, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{
			DeploymentID: m.dep, Revision: deployment.RevisionInput{ImageID: &image, Activate: activate},
		})
		wantKind(t, err, errcode.Conflict)
		if !strings.Contains(err.Error(), "moved to a model deployment") {
			t.Errorf("activate %v: %v", activate, err)
		}
	}
	if after := state(); after != before {
		t.Fatalf("a refused add changed the deployment\nbefore %s\n after %s", before, after)
	}
	e.wantMigrated(t, m.dep, false)

	general, err := e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: deployment.RevisionInput{ImageID: &image},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: general.ID, Revision: deployment.RevisionInput{ImageID: &image}}); err != nil {
		t.Fatal(err)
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
	in := deployment.ActivateInput{DeploymentID: m.dep, RevisionID: m.third}
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range 4 {
		wg.Go(func() { _, errs[i] = store.Migrate(t.Context(), m.dep) })
	}
	wg.Go(func() { _, errs[4] = e.store.ActivateRevision(e.admin, in) })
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
