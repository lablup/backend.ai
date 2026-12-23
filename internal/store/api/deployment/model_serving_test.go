package deploymentstore_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// rowsOf is every row of a model deployment without its ids and times.
func (e *env) rowsOf(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	out := e.text(t, `WITH strip AS (SELECT ARRAY['id','created_at','updated_at','state_changed_at','deployment_id',
		'deployment_revision_id','model_deployment_id','model_revision_id','primary_replica_group_id','target_revision_id'] AS keys)
	SELECT jsonb_build_array(
		(SELECT to_jsonb(d) - s.keys FROM deployments d, strip s WHERE d.id = $1),
		(SELECT jsonb_agg(to_jsonb(v) - s.keys) FROM deployment_revisions v, strip s WHERE v.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(p) - s.keys ORDER BY p.position) FROM deployment_revision_ports p
			JOIN deployment_revisions v ON v.id = p.deployment_revision_id, strip s WHERE v.deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(m) - s.keys ORDER BY m.id) FROM deployment_revision_mounts m
			JOIN deployment_revisions v ON v.id = m.deployment_revision_id, strip s WHERE v.deployment_id = $1),
		(SELECT count(*) FROM deployment_revision_runtime_variant_preset_values p
			JOIN deployment_revisions v ON v.id = p.deployment_revision_id WHERE v.deployment_id = $1),
		(SELECT to_jsonb(m) - s.keys FROM model_deployments m, strip s WHERE m.id = $1),
		(SELECT jsonb_agg(to_jsonb(r) - s.keys) FROM model_revisions r, strip s WHERE r.model_deployment_id = $1),
		(SELECT jsonb_agg(to_jsonb(p) - s.keys ORDER BY p.key) FROM model_revision_preset_values p
			JOIN model_revisions r ON r.id = p.model_revision_id, strip s WHERE r.model_deployment_id = $1))::text`, id.UUID())
	return strings.ReplaceAll(out, id.UUID().String(), "<id>")
}

func (e *env) fullModelInput(t *testing.T) deployment.CreateInput {
	t.Helper()
	in := e.modelInput(t)
	in.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "MODE"), Value: "fast"}}
	in.Revision.ModelDefinition = []byte(`{"models": [{"name": "asked"}]}`)
	subpath := "weights"
	in.Revision.ModelMount.Subpath = &subpath
	return in
}

func TestCreateWithAModelMakesTheModelDeploymentOfTheModelDeploymentAPI(t *testing.T) {
	e := newEnv(t)
	in := e.fullModelInput(t)
	got, err := e.store.Create(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	want, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	if got.ManagedBy == nil || *got.ManagedBy != deployment.ManagerModelDeployment || got.TargetRevisionID == nil {
		t.Fatalf("deployment = %+v", got)
	}
	if _, err := e.store.GetModel(e.admin, entity.NewID[modeldeployment.Kind](got.ID.UUID())); err != nil {
		t.Fatal(err)
	}
	a, b := e.rowsOf(t, got.ID), e.rowsOf(t, entity.NewID[entity.DeploymentKind](want.ID.UUID()))
	if a != b {
		t.Fatalf("rows differ\n got %s\nwant %s", a, b)
	}
}

func TestTheDeploymentAPIAnswersTheModelValues(t *testing.T) {
	e := newEnv(t)
	in := e.fullModelInput(t)
	owned, err := e.store.Create(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	old := e.oldModel(t, deployment.CreateInput{
		ProjectID: in.ProjectID, ResourceGroupID: in.ResourceGroupID, Name: "old",
		Revision: deployment.RevisionInput{ImageID: in.Revision.ImageID},
	}, in.Revision.ModelMount.VFolderID)
	for name, d := range map[string]deployment.Deployment{"owned": owned, "not migrated": old} {
		id := entity.NewFieldID[deployment.RevisionKind](*d.TargetRevisionID)
		one, err := e.store.GetRevision(e.admin, id)
		if err != nil {
			t.Fatal(err)
		}
		page, err := e.store.SearchRevisions(e.admin, d.ID, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{})
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("%s: search = %+v, %v", name, page, err)
		}
		for _, v := range []deployment.Revision{one, page.Items[0]} {
			if v.RuntimeVariantID == nil || v.RuntimeVariantID.UUID() != e.variant || v.ModelMount == nil ||
				v.ModelMount.VFolderID == nil || *v.ModelMount.VFolderID != in.Revision.ModelMount.VFolderID {
				t.Fatalf("%s: revision = %+v", name, v)
			}
			if name == "owned" && (v.ModelMount.Subpath == nil || *v.ModelMount.Subpath != "weights" ||
				len(v.PresetValues) != 1 || v.PresetValues[0].Value != "fast" || !strings.Contains(string(v.ModelDefinition), `"asked"`)) {
				t.Fatalf("%s: model values = %+v %s", name, v, v.ModelDefinition)
			}
		}
	}

	// A filter on a model value finds what the revision answers.
	folder := in.Revision.ModelMount.VFolderID.UUID()
	variant := e.variant
	filter := deployment.RevisionFilter{ModelVFolderID: &query.UUIDFilter{Equals: &folder}, RuntimeVariantID: &query.UUIDFilter{Equals: &variant}}
	found, err := e.store.AdminSearchRevisions(e.admin, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{Filter: filter})
	if err != nil || found.Total != 2 {
		t.Fatalf("filter = %d, %v", found.Total, err)
	}
	other := uuid.Must(uuid.NewV7())
	found, err = e.store.AdminSearchRevisions(e.admin, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{
		Filter: deployment.RevisionFilter{ModelVFolderID: &query.UUIDFilter{NotEquals: &other}},
	})
	if err != nil || found.Total != 2 {
		t.Fatalf("not equals = %d, %v", found.Total, err)
	}
	of, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: deployment.Filter{
		Revisions: &query.Relation[deployment.RevisionFilter]{Some: &deployment.RevisionFilter{ModelVFolderID: &query.UUIDFilter{Equals: &folder}}},
	}})
	if err != nil || of.Total != 2 {
		t.Fatalf("deployments by model folder = %d, %v", of.Total, err)
	}
}

func TestTheRevisionListReadsInAConstantNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	in := e.fullModelInput(t)
	d, err := e.store.Create(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: in.Revision}, noFile()); err != nil {
			t.Fatal(err)
		}
	}
	traced := &statements{}
	cfg := e.pool.Config()
	cfg.ConnConfig.Tracer = traced
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noAudit{},
		History: history.New(), Positions: writepos.New(), Wakeup: e.wake, Graph: graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(limit int) int32 {
		traced.n.Store(0)
		res, err := store.SearchRevisions(e.admin, d.ID, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{Page: query.Page{Limit: &limit}})
		if err != nil || len(res.Items) != limit || slices.ContainsFunc(res.Items, func(v deployment.Revision) bool { return v.ModelMount == nil }) {
			t.Fatalf("search = %+v, %v", res, err)
		}
		return traced.n.Load()
	}
	if one, three := count(1), count(3); one != three {
		t.Fatalf("statements = %d for one revision, %d for three", one, three)
	}
}

func TestCreateWithAModelNeedsTheCreateOfModelDeployments(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	project := in.ProjectID.Runtime()
	e.provisionIn(t, in.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, in.Revision.ModelMount.VFolderID.Runtime(), project)
	user := e.grantedUser(t, map[entity.Type]rbac.Permission{
		deployment.Type(): rbac.PermissionCreate, entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead,
	})
	_, err := e.store.Create(user, in, noFile())
	wantKind(t, err, errcode.Forbidden)
	for _, table := range []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions", "replica_groups", "session_groups"} {
		if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
}

func TestCreateWithAModelRefusesWhatTheModelDeploymentDoesNotTake(t *testing.T) {
	e := newEnv(t)
	command := "my-command"
	for name, c := range map[string]struct {
		change func(*deployment.RevisionInput)
		reason string
	}{
		"ports": {func(r *deployment.RevisionInput) {
			r.Ports = []deployment.Port{{Port: 1, Protocol: deployment.PortHTTP}}
		}, "model definition"},
		"a health check": {func(r *deployment.RevisionInput) {
			r.Ports = []deployment.Port{{Port: 1, Protocol: deployment.PortHTTP}}
			r.HealthCheck = &deployment.HealthCheckInput{Port: 1}
		}, "model definition"},
		"a startup command over the one of the definition": {func(r *deployment.RevisionInput) { r.StartupCommand = &command }, "startupCommand"},
		"a definition with no port": {func(r *deployment.RevisionInput) {
			r.ModelDefinition = []byte(`{"models":[{"service":{"port":null}}]}`)
		}, "port"},
	} {
		in := e.modelInput(t)
		if name == "a definition with no port" {
			e.exec(t, `UPDATE runtime_variants SET default_model_definition = '{}' WHERE id = $1`, e.variant)
		}
		c.change(&in.Revision)
		_, err := e.store.Create(e.admin, in, noFile())
		wantKind(t, err, errcode.InvalidInput)
		if !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM deployments`); n != 0 {
		t.Errorf("deployments has %d rows", n)
	}
}
