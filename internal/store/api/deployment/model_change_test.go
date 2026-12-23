package deploymentstore_test

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// servedModel is a model deployment of the admin with the input it was made from.
type servedModel struct {
	id  modeldeployment.ModelDeploymentID
	dep entity.DeploymentID
	in  deployment.CreateInput
}

func (e *env) servedModel(t *testing.T) servedModel {
	t.Helper()
	in := e.modelInput(t)
	got, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	return servedModel{id: got.ID, dep: entity.NewID[entity.DeploymentKind](got.ID.UUID()), in: in}
}

func (m servedModel) revisionInput(activate bool) deployment.AddModelRevisionInput {
	rev := m.in.Revision
	rev.Activate = activate
	return deployment.AddModelRevisionInput{ModelDeploymentID: m.id, Revision: rev}
}

func (e *env) modelRevisions(t *testing.T, id modeldeployment.ModelDeploymentID) []deployment.ModelRevision {
	t.Helper()
	res, err := e.store.SearchModelRevisions(e.admin, id, query.Page{}, query.Skip{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

func (e *env) targetRevision(t *testing.T, id entity.DeploymentID) deployment.RevisionID {
	t.Helper()
	d, err := e.store.Get(e.admin, id)
	if err != nil || d.TargetRevisionID == nil {
		t.Fatalf("deployment = %+v, %v", d, err)
	}
	return entity.NewFieldID[deployment.RevisionKind](*d.TargetRevisionID)
}

func TestAddAndActivateModelRevision(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	first := e.modelRevisions(t, m.id)[0]

	added, err := e.store.AddModelRevision(e.admin, m.revisionInput(false), noFile())
	if err != nil || added.RevisionNumber != 2 || added.DeploymentRevisionID == nil {
		t.Fatalf("added = %+v, %v", added, err)
	}
	if got := e.targetRevision(t, m.dep); got != *first.DeploymentRevisionID {
		t.Fatalf("an add without activate moved the target to %v", got)
	}
	activate := func(id deployment.ModelRevisionID) error {
		_, err := e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{ModelDeploymentID: m.id, RevisionID: id})
		return err
	}
	if err := activate(added.ID); err != nil || e.targetRevision(t, m.dep) != *added.DeploymentRevisionID {
		t.Fatalf("activation: %v", err)
	}
	if err := activate(first.ID); err != nil || e.targetRevision(t, m.dep) != *first.DeploymentRevisionID {
		t.Fatalf("rollback: %v", err)
	}
	third, err := e.store.AddModelRevision(e.admin, m.revisionInput(true), noFile())
	if err != nil || e.targetRevision(t, m.dep) != *third.DeploymentRevisionID {
		t.Fatalf("add with activate = %+v, %v", third, err)
	}

	other := e.servedModel(t)
	wantKind(t, activate(e.modelRevisions(t, other.id)[0].ID), errcode.NotFound)
	// The add past the limit removes the deployment revision of the second model revision.
	if _, err := e.store.UpdateModel(e.admin, m.id, deployment.ModelUpdateInput{RevisionHistoryLimit: patch.Set(int32(1))}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AddModelRevision(e.admin, m.revisionInput(false), noFile()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM model_revisions WHERE id = $1 AND deployment_revision_id IS NULL`, added.ID.UUID()); n != 1 {
		t.Fatal("the deployment revision of the second model revision is not removed")
	}
	wantKind(t, activate(added.ID), errcode.Conflict)

	missing := m.revisionInput(false)
	missing.Revision.ModelMount = nil
	_, err = e.store.AddModelRevision(e.admin, missing, noFile())
	wantKind(t, err, errcode.InvalidInput)
	general := m.revisionInput(false)
	general.ModelDeploymentID = entity.NewID[modeldeployment.Kind](e.insert(t, fixture{name: "general"}).UUID())
	_, err = e.store.AddModelRevision(e.admin, general, noFile())
	wantKind(t, err, errcode.NotFound)
}

func TestConcurrentAddsOfModelRevisionsDoNotRepeatANumber(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = e.store.AddModelRevision(e.admin, m.revisionInput(false), noFile()) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var numbers []int32
	for _, v := range e.modelRevisions(t, m.id) {
		numbers = append(numbers, v.RevisionNumber)
	}
	if !slices.Equal(numbers, []int32{5, 4, 3, 2, 1}) {
		t.Fatalf("numbers = %v", numbers)
	}
}

func TestUpdateTerminateAndPurgeAModelDeployment(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	got, err := e.store.UpdateModel(e.admin, m.id, deployment.ModelUpdateInput{Name: patch.Set("renamed"), RevisionHistoryLimit: patch.Set(int32(3))})
	if err != nil || got.ID != m.id {
		t.Fatalf("update = %+v, %v", got, err)
	}
	d, err := e.store.Get(e.admin, m.dep)
	if err != nil || d.Name != "renamed" || d.RevisionHistoryLimit != 3 {
		t.Fatalf("deployment = %+v, %v", d, err)
	}
	bulk, err := e.store.PartialBulkUpdateModel(e.admin, []deployment.ModelUpdateItem{{ID: m.id, Input: deployment.ModelUpdateInput{Name: patch.Set("again")}}})
	if err != nil || len(bulk.Successes) != 1 {
		t.Fatalf("bulk update = %+v, %v", bulk, err)
	}

	_, err = e.store.PurgeModel(e.admin, m.id)
	wantKind(t, err, errcode.Conflict)
	stopped, err := e.store.PartialBulkTerminateModel(e.admin, deployment.BulkTerminateModelInput{IDs: []modeldeployment.ModelDeploymentID{m.id}})
	if err != nil || len(stopped.Successes) != 1 {
		t.Fatalf("bulk terminate = %+v, %v", stopped, err)
	}
	if _, err := e.store.TerminateModel(e.admin, m.id, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	if d, err = e.store.Get(e.admin, m.dep); err != nil || d.DesiredState != deployment.DesiredTerminated {
		t.Fatalf("deployment = %+v, %v", d, err)
	}
	_, err = e.store.UpdateModel(e.admin, m.id, deployment.ModelUpdateInput{Name: patch.Set("late")})
	wantKind(t, err, errcode.Conflict)

	e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() WHERE id = $1`, m.dep.UUID())
	// The worker gives a session group it makes a node.
	group := entity.NewID[entity.SessionGroupKind](e.scan(t, `SELECT session_group_id FROM replica_groups WHERE deployment_id = $1`, m.dep.UUID()))
	e.provision(t, group.Runtime())
	if _, err := e.store.PurgeModel(e.admin, m.id); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`SELECT count(*) FROM deployments WHERE id = $1`,
		`SELECT count(*) FROM model_deployments WHERE id = $1`,
		`SELECT count(*) FROM model_revisions WHERE model_deployment_id = $1`,
		`SELECT count(*) FROM virtual_entities WHERE entity_id = $1 AND entity_type IN ('deployment', 'model_deployment')`,
	} {
		if n := e.count(t, sql, m.dep.UUID()); n != 0 {
			t.Fatalf("%s = %d", sql, n)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, group.UUID()); n != 0 {
		t.Fatalf("%d nodes of the session group", n)
	}
	_, err = e.store.PurgeModel(e.admin, m.id)
	wantKind(t, err, errcode.NotFound)
}

func TestModelDeploymentChangesNeedTheModelDeploymentPermission(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	revision := e.modelRevisions(t, m.id)[0].ID
	changes := map[string]func(context.Context) error{
		"add": func(ctx context.Context) error {
			_, err := e.store.AddModelRevision(ctx, m.revisionInput(false), noFile())
			return err
		},
		"activate": func(ctx context.Context) error {
			_, err := e.store.ActivateModelRevision(ctx, deployment.ActivateModelInput{ModelDeploymentID: m.id, RevisionID: revision})
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := e.store.UpdateModel(ctx, m.id, deployment.ModelUpdateInput{Name: patch.Set("x")})
			return err
		},
		"terminate": func(ctx context.Context) error {
			_, err := e.store.TerminateModel(ctx, m.id, deployment.TerminateInput{})
			return err
		},
		"force terminate": func(ctx context.Context) error {
			_, err := e.store.TerminateModel(ctx, m.id, deployment.TerminateInput{Force: true})
			return err
		},
		"purge": func(ctx context.Context) error {
			_, err := e.store.PurgeModel(ctx, m.id)
			return err
		},
	}
	users := []context.Context{
		e.projectUser(t, deployment.Type()),
		e.grantedUser(t, map[entity.Type]rbac.Permission{modeldeployment.Kind{}.Type(): rbac.PermissionRead}),
	}
	for name, change := range changes {
		for _, user := range users {
			t.Run(name, func(t *testing.T) { wantKind(t, change(user), errcode.Forbidden) })
		}
	}
}

func TestOwnedDeploymentThroughTheDeploymentAPI(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	before, err := e.store.Get(e.admin, m.dep)
	if err != nil {
		t.Fatal(err)
	}

	refused := map[string]deployment.UpdateInput{
		"name":     {Name: patch.Set("x")},
		"strategy": {Strategy: patch.Set(deployment.StrategyBlueGreen), StrategySettings: patch.Set(json.RawMessage(`{}`))},
		"settings": {StrategySettings: patch.Set(json.RawMessage(`{}`))},
		"timeout":  {DeployingTimeoutSecs: patch.Set(int32(10))},
		"history":  {RevisionHistoryLimit: patch.Set(int32(2))},
		"mixed":    {ReplicaCount: patch.Set(int32(7)), Name: patch.Set("x")},
	}
	for name, in := range refused {
		t.Run(name, func(t *testing.T) {
			_, err := e.store.Update(e.admin, m.dep, in)
			wantKind(t, err, errcode.Conflict)
		})
	}
	after, err := e.store.Get(e.admin, m.dep)
	if err != nil || after.Name != before.Name || after.ReplicaCount != before.ReplicaCount {
		t.Fatalf("a refused update changed the deployment: %+v, %v", after, err)
	}
	allowed := map[string]deployment.UpdateInput{
		"replica count": {ReplicaCount: patch.Set(int32(7))},
		"public":        {OpenToPublic: patch.Set(true)},
		"route port":    {RoutePort: patch.Set(int32(8000))},
		"tags":          {Tags: patch.Set([]string{"a"})},
		"agent policy":  {AgentSelectionPolicy: patch.Set(deployment.AgentSelectionPreferred)},
	}
	for name, in := range allowed {
		if _, err := e.store.Update(e.admin, m.dep, in); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := e.store.CreateToken(e.admin, m.dep, deployment.AccessTokenInput{}); err != nil {
		t.Fatalf("access token: %v", err)
	}

	preset := e.scan(t, `INSERT INTO metric_presets (name, metric_name, query_template, filter_labels, group_labels, target_type)
		VALUES ($1, 'm', 'avg(m{${{labels}}}) by (${{group_by}})', '{}', '{}', 'session') RETURNING id`, "mp"+suffix())
	minimum := "0.5"
	rule := deployment.RuleInput{MetricPresetID: entity.NewID[entity.MetricPresetKind](preset), StepSize: 1, CooldownSeconds: 60, MinThreshold: &minimum}
	if _, err := e.store.CreateRule(e.admin, m.dep, rule); err != nil {
		t.Fatalf("auto scaling rule: %v", err)
	}

	add := deployment.AddRevisionInput{DeploymentID: m.dep, Revision: m.in.Revision}
	add.Revision.Activate = true
	rev, err := e.store.AddRevision(e.admin, add, noFile())
	if err != nil || rev.RevisionNumber != 2 || rev.ModelMount != nil || e.targetRevision(t, m.dep) != rev.ID {
		t.Fatalf("revision = %+v, %v", rev, err)
	}
	items := e.modelRevisions(t, m.id)
	if len(items) != 2 || items[0].DeploymentRevisionID == nil || *items[0].DeploymentRevisionID != rev.ID {
		t.Fatalf("model revisions = %+v", items)
	}
	image := *m.in.Revision.ImageID
	_, err = e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: m.dep, Revision: deployment.RevisionInput{ImageID: &image}}, noFile())
	wantKind(t, err, errcode.Conflict)

	first := *items[1].DeploymentRevisionID
	if _, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: m.dep, RevisionID: first}); err != nil || e.targetRevision(t, m.dep) != first {
		t.Fatalf("activate: %v", err)
	}
	if _, err := e.store.Terminate(e.projectUser(t, modeldeployment.Kind{}.Type()), m.dep, deployment.TerminateInput{}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
}

func TestAGeneralDeploymentTakesAModelOnlyWhileItIsNotMigrated(t *testing.T) {
	e := newEnv(t)
	image, folder := e.image(t), e.modelFolder(t)
	create := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: deployment.RevisionInput{ImageID: &image},
	}
	general, err := e.store.Create(e.admin, create)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: general.ID, Revision: e.revisionInput(t, image, folder)}, noFile())
	wantKind(t, err, errcode.Conflict)

	create.Name, create.Revision = "model", e.revisionInput(t, image, folder)
	legacy, err := e.store.Create(e.admin, create)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: legacy.ID, Revision: e.revisionInput(t, image, folder)}, noFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, legacy.ID, deployment.UpdateInput{Name: patch.Set("renamed")}); err != nil {
		t.Fatal(err)
	}
}
