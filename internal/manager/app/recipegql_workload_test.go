package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// recipeStatements counts the statements that read a recipe table.
type recipeStatements struct{ n atomic.Int64 }

func (s *recipeStatements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM recipe") {
		s.n.Add(1)
	}
	return ctx
}

func (*recipeStatements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// sessionReads and deploymentReads are the Ops of the stores for the reads of the test.
type sessionReads struct {
	sessionapi.Ops
	store *sessionstore.Store
}

func (s sessionReads) BulkGet(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Session], error) {
	return s.store.BulkGet(ctx, ids)
}

func (s sessionReads) Details(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
	return s.store.Details(ctx, ids)
}

type deploymentReads struct {
	deploymentapi.Ops
	store *deploymentstore.Store
}

func (d deploymentReads) BulkGetRevision(ctx context.Context, ids []deployment.RevisionID) (query.Partial[deployment.RevisionID, deployment.Revision], error) {
	return d.store.BulkGetRevision(ctx, ids)
}

func (d deploymentReads) BulkGetModelRevision(ctx context.Context, ids []deployment.ModelRevisionID) (query.Partial[deployment.ModelRevisionID, deployment.ModelRevision], error) {
	return d.store.BulkGetModelRevision(ctx, ids)
}

type workloadEnv struct {
	pool       *pgxpool.Pool
	statements *recipeStatements
	handler    http.Handler
	// reader has the READ of the recipes and of the workloads, other that of the workloads.
	reader, other entity.UserID
	// sessions started from the recipes at the same index; bare started from none.
	sessions []string
	bare     string
	bareID   entity.SessionID
	// sessionIDs are the ids of sessions.
	sessionIDs []entity.SessionID
	recipes    []recipe.Recipe
	// revision and modelRevision are the node ids of a revision started from the first recipe.
	revision, modelRevision string
	// revisionIDs and modelRevisionIDs are the revisions of one deployment of each kind,
	// started from the recipe at the same index.
	revisionIDs, modelRevisionIDs []uuid.UUID
	deploymentID                  entity.DeploymentID
	modelID                       entity.DeploymentID
	recipeStore                   *recipestore.Store
	sessionStore                  *sessionstore.Store
	deploymentStore               *deploymentstore.Store
}

func newWorkloadEnv(t *testing.T) *workloadEnv {
	t.Helper()
	e := &workloadEnv{statements: &recipeStatements{}}
	config := migrationtest.New(t).Config()
	config.ConnConfig.Tracer = e.statements
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	e.pool = pool

	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	gate, pools := rbacstore.NewGate(rbacstore.NewReader(), singletons), db.NewPools(pool, nil, nil, "")
	recipes, err := recipestore.New(recipestore.Deps{Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()}, Graph: graph.New(), History: history.New(), Wakeup: wake})
	require.NoError(t, err)
	sessions, err := sessionstore.New(sessionstore.Deps{Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()}, Graph: graph.New(), History: history.New(), Wakeup: wake})
	require.NoError(t, err)
	deployments, err := deploymentstore.New(deploymentstore.Deps{Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()}, Graph: graph.New(), History: history.New(), Wakeup: wake})
	require.NoError(t, err)

	e.recipeStore, e.sessionStore, e.deploymentStore = recipes, sessions, deployments

	f := sessionstoretest.NewFixture(t, pool)
	domain := f.Domain()
	project, recipeProject := f.Project(domain), f.Project(domain)
	e.reader, e.other = f.User(domain), f.User(domain)
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{e.reader, e.other}, Grants: []seed.Grant{
		{On: session.Type(), Perm: rbac.PermissionRead},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: recipeProject.Runtime(), Users: []entity.UserID{e.reader}, Grants: []seed.Grant{{On: recipe.Type(), Perm: rbac.PermissionRead}}})

	admin := actorContext(t.Context(), f.User(domain), rbac.Superadmin)
	parsed := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.NoError(t, err)
		return s
	}
	group := f.Group("workload")
	exec := func(sql string, args ...any) {
		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	for _, name := range []string{"alpha-recipe", "bravo-recipe", "charlie-recipe"} {
		made, err := recipes.Create(admin, recipe.CreateInput{
			Name: name, Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &recipeProject, Common: parsed(`{}`),
			Configurations: []recipe.Configuration{{Name: name + "-cpu", Order: 1, Settings: parsed(`{"tag":"a"}`), Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
		})
		require.NoError(t, err)
		e.recipes = append(e.recipes, made)
		// The workloads keep the first revision; the recipe moves to a second one.
		var second uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs)
			SELECT recipe_id, 2, common_settings, inputs FROM recipe_revisions WHERE id = $1 RETURNING id`, made.Revision.ID.UUID()).Scan(&second))
		exec(`UPDATE recipes SET current_revision_id = $2 WHERE id = $1`, made.ID.UUID(), second)
		id := f.Session(sessionstoretest.SessionSpec{Project: project, User: e.reader, Group: group})
		exec(`UPDATE sessions SET recipe_revision_id = $2, recipe_configuration_id = $3, recipe_changed_fields = '{environ}' WHERE id = $1`,
			id.UUID(), made.Revision.ID.UUID(), made.Revision.Configurations[0].ID.UUID())
		e.sessions = append(e.sessions, compat.EncodeID("Session", id))
		e.sessionIDs = append(e.sessionIDs, id)
	}
	e.bareID = f.Session(sessionstoretest.SessionSpec{Project: project, User: e.reader, Group: group})
	e.bare = compat.EncodeID("Session", e.bareID)

	// Revisions of one deployment of each kind, with no other row of the deployment.
	e.deploymentID, e.modelID = entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	f.Provision(e.deploymentID.Runtime(), project.Runtime())
	f.Provision(entity.NewID[entity.DeploymentKind](e.modelID.UUID()).Runtime(), project.Runtime())
	require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		for _, row := range []struct {
			sql   string
			owner uuid.UUID
			into  *[]uuid.UUID
		}{
			{`INSERT INTO deployment_revisions (deployment_id, revision_number, recipe_revision_id, recipe_configuration_id, recipe_changed_fields) VALUES ($1, $2, $3, $4, '{environ}') RETURNING id`,
				e.deploymentID.UUID(), &e.revisionIDs},
			{`INSERT INTO model_revisions (model_deployment_id, revision_number, recipe_revision_id, recipe_configuration_id, recipe_changed_fields) VALUES ($1, $2, $3, $4, '{environ}') RETURNING id`,
				e.modelID.UUID(), &e.modelRevisionIDs},
		} {
			for i, r := range e.recipes {
				var id uuid.UUID
				if err := tx.QueryRow(t.Context(), row.sql, row.owner, i+1, r.Revision.ID.UUID(), r.Revision.Configurations[0].ID.UUID()).Scan(&id); err != nil {
					return err
				}
				*row.into = append(*row.into, id)
			}
		}
		return nil
	}))
	e.revision = compat.EncodeRelayID("DeploymentRevision", e.revisionIDs[0])
	e.modelRevision = compat.EncodeRelayID("ModelRevision", e.modelRevisionIDs[0])

	root := &resolver.Resolver{}
	root.UseRecipes(recipes)
	root.UseSessions(sessionReads{store: sessions})
	root.UseDeployments(deploymentReads{store: deployments})
	// A slow run must not split the ids of one request into two batches.
	root.Options.NodeWait = 200 * time.Millisecond
	e.handler = resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	return e
}

func actorContext(ctx context.Context, id entity.UserID, role rbac.SystemRole) context.Context {
	ctx = requestctx.WithClientIP(requestctx.WithRequestID(ctx, "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

const workloadFields = `recipe { name currentRevision { revisionNumber } } recipeRevision { revisionNumber }
	recipeConfiguration { name } recipeChangedFields`

// read answers the nodes of the ids to the user and the number of statements that read a
// recipe table.
func (e *workloadEnv) read(t *testing.T, user entity.UserID, ids ...string) (string, int64) {
	t.Helper()
	list, err := json.Marshal(ids)
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{"query": `{ nodes(ids: ` + string(list) + `) {
		... on Session { ` + workloadFields + ` }
		... on DeploymentRevision { ` + workloadFields + ` }
		... on ModelRevision { ` + workloadFields + ` } } }`})
	require.NoError(t, err)
	e.statements.n.Store(0)
	got := e.post(t, user, rbac.User, string(body))
	return got, e.statements.n.Load()
}

// post runs one GraphQL request body and answers the response, which has no error.
func (e *workloadEnv) post(t *testing.T, user entity.UserID, role rbac.SystemRole, body string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(actorContext(t.Context(), user, role), http.MethodPost, "/admin/gql", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	require.NotContains(t, rec.Body.String(), `"errors"`)
	return rec.Body.String()
}

func TestAWorkloadShowsTheRecipeItStartedFrom(t *testing.T) {
	t.Parallel()
	e := newWorkloadEnv(t)
	workloads := []string{e.sessions[0], e.revision, e.modelRevision}

	got, _ := e.read(t, e.reader, workloads...)
	node := `{"recipe":{"name":"alpha-recipe","currentRevision":{"revisionNumber":2}},"recipeRevision":{"revisionNumber":1},` +
		`"recipeConfiguration":{"name":"alpha-recipe-cpu"},"recipeChangedFields":["environ"]}`
	require.JSONEq(t, `{"data":{"nodes":[`+node+`,`+node+`,`+node+`]}}`, got)

	got, _ = e.read(t, e.other, workloads...)
	node = `{"recipe":null,"recipeRevision":null,"recipeConfiguration":null,"recipeChangedFields":["environ"]}`
	require.JSONEq(t, `{"data":{"nodes":[`+node+`,`+node+`,`+node+`]}}`, got)
	require.NotContains(t, got, "alpha-recipe")
	require.NotContains(t, got, e.recipes[0].ID.String())

	got, statements := e.read(t, e.reader, e.bare)
	require.JSONEq(t, `{"data":{"nodes":[{"recipe":null,"recipeRevision":null,"recipeConfiguration":null,"recipeChangedFields":[]}]}}`, got)
	require.Zero(t, statements)

	_, one := e.read(t, e.reader, e.sessions[0])
	require.Positive(t, one)
	got, three := e.read(t, e.reader, e.sessions...)
	for _, r := range e.recipes {
		require.Contains(t, got, r.Name)
	}
	require.Equal(t, one, three)

	// A deleted recipe is shown as recipe(id) shows it.
	_, err := e.pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.recipes[0].ID.UUID())
	require.NoError(t, err)
	got, _ = e.read(t, e.reader, e.sessions[0])
	require.Contains(t, got, "alpha-recipe")
}
