package deploymentstore_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

func (e *env) fullModelInput(t *testing.T) deployment.CreateInput {
	t.Helper()
	in := e.modelInput(t)
	in.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "MODE"), Value: "fast"}}
	in.Revision.ModelDefinition = []byte(`{"models": [{"name": "asked"}]}`)
	subpath := "weights"
	in.Revision.ModelMount.Subpath = &subpath
	return in
}

// createModel creates the model deployment of in and answers the deployment it owns.
func (e *env) createModel(t *testing.T, in deployment.CreateInput) deployment.Deployment {
	t.Helper()
	m, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.store.Get(e.admin, entity.NewID[entity.DeploymentKind](m.ID.UUID()))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTheDeploymentAPITakesNoModel(t *testing.T) {
	e := newEnv(t)
	owned := e.createModel(t, e.modelInput(t))
	in := e.fullModelInput(t)
	in.Name = "refused"
	tables := []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions", "replica_groups", "session_groups"}
	before := map[string]int{}
	for _, table := range tables {
		before[table] = e.count(t, `SELECT count(*) FROM `+table)
	}
	_, err := e.store.Create(e.admin, in)
	wantKind(t, err, errcode.InvalidInput)
	_, err = e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: owned.ID, Revision: in.Revision})
	wantKind(t, err, errcode.InvalidInput)
	for _, table := range tables {
		if n := e.count(t, `SELECT count(*) FROM `+table); n != before[table] {
			t.Errorf("%s has %d rows, want %d", table, n, before[table])
		}
	}
}

func TestTheRevisionListReadsInAConstantNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	in := e.fullModelInput(t)
	d := e.createModel(t, in)
	model := entity.NewID[entity.DeploymentKind](d.ID.UUID())
	for range 2 {
		if _, err := e.store.AddModelRevision(e.admin, deployment.AddModelRevisionInput{ModelDeploymentID: model, Revision: in.Revision}, noFile()); err != nil {
			t.Fatal(err)
		}
	}
	traced := &statements{}
	cfg := e.pool.Config()
	dbtest.Trace(cfg, traced)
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
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noAudit{}, Positions: writepos.New()},
		History:  history.New(),
		Wakeup:   e.wake,
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(limit int) int32 {
		traced.n.Store(0)
		res, err := store.SearchRevisions(e.admin, d.ID, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{Page: query.Page{Limit: &limit}})
		if err != nil || len(res.Items) != limit || slices.ContainsFunc(res.Items, func(v deployment.Revision) bool { return len(v.Mounts) == 0 }) {
			t.Fatalf("search = %+v, %v", res, err)
		}
		return traced.n.Load()
	}
	if one, three := count(1), count(3); one != three {
		t.Fatalf("statements = %d for one revision, %d for three", one, three)
	}
}

func TestCreateModelNeedsTheCreateOfDeployments(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	project := in.ProjectID.Runtime()
	e.provisionIn(t, in.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, in.Revision.ModelMount.VFolderID.Runtime(), project)
	user := e.grantedUser(t, map[entity.Type]rbac.Permission{
		deployment.Type(): rbac.PermissionRead, ingress.Kind{}.Type(): rbac.PermissionCreate,
		entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead,
	})
	_, err := e.store.CreateModel(user, in, noFile())
	wantKind(t, err, errcode.Forbidden)
	for _, table := range []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions", "replica_groups", "session_groups"} {
		if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
}

func TestCreateModelRefusesWhatTheModelDeploymentDoesNotTake(t *testing.T) {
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
		"a health check alone": {func(r *deployment.RevisionInput) { r.HealthCheck = &deployment.HealthCheckInput{Port: 1} }, "model definition"},
		"a metrics endpoint alone": {func(r *deployment.RevisionInput) {
			r.MetricsEndpoint = &deployment.MetricsEndpoint{Port: 1, Path: "/metrics"}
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
		_, err := e.store.CreateModel(e.admin, in, noFile())
		wantKind(t, err, errcode.InvalidInput)
		if !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM deployments`); n != 0 {
		t.Errorf("deployments has %d rows", n)
	}
}
