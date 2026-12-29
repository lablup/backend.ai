package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	agentsrest "github.com/lablup/backend.ai/internal/api/rest/agents"
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func (s sessionReads) Get(ctx context.Context, id entity.SessionID) (session.Session, error) {
	return s.store.Get(ctx, id)
}

func (s sessionReads) MySearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error) {
	return s.store.MySearch(ctx, in)
}

func (s sessionReads) GlobalSearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error) {
	return s.store.GlobalSearch(ctx, in)
}

func (d deploymentReads) GetRevision(ctx context.Context, id deployment.RevisionID) (deployment.Revision, error) {
	return d.store.GetRevision(ctx, id)
}

func (d deploymentReads) SearchRevisions(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error) {
	return d.store.SearchRevisions(ctx, id, in)
}

func (d deploymentReads) AdminSearchRevisions(ctx context.Context, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error) {
	return d.store.AdminSearchRevisions(ctx, in)
}

func (d deploymentReads) SearchModelRevisions(ctx context.Context, id modeldeployment.ModelDeploymentID, page query.Page, skip query.Skip) (query.Result[deployment.ModelRevision], error) {
	return d.store.SearchModelRevisions(ctx, id, page, skip)
}

// agentSessions answers the sessions of the env as those of any agent.
type agentSessions struct {
	agentapi.Ops
	e *workloadEnv
}

func (a agentSessions) SearchSessions(ctx context.Context, _ []entity.AgentID, _ session.SearchInput) (query.Result[session.Session], error) {
	res, err := a.e.sessionStore.BulkGet(ctx, a.e.sessionIDs)
	return query.Result[session.Session]{Items: res.Successes, Total: len(res.Successes)}, err
}

// shown is what a response shows of the recipe of one workload.
type shown struct {
	ID              uuid.UUID  `json:"id"`
	RecipeID        *uuid.UUID `json:"recipe_id"`
	RevisionID      *uuid.UUID `json:"recipe_revision_id"`
	ConfigurationID *uuid.UUID `json:"recipe_configuration_id"`
	ChangedFields   []string   `json:"recipe_changed_fields"`
}

func (e *workloadEnv) rest() http.Handler {
	mux, v := http.NewServeMux(), validate.New()
	sessions, deployments := sessionReads{store: e.sessionStore}, deploymentReads{store: e.deploymentStore}
	sessionsrest.Mount(mux, "", sessionsrest.Stores{Sessions: sessions, Recipes: e.recipeStore}, v)
	deploymentsrest.Mount(mux, "", deploymentsrest.Stores{Deployments: deployments, Recipes: e.recipeStore}, v)
	modeldeploymentsrest.Mount(mux, "", modeldeploymentsrest.Stores{Deployments: deployments, Recipes: e.recipeStore}, v)
	agentsrest.Mount(mux, "", agentsrest.Stores{Agents: agentSessions{e: e}, Sessions: sessions, Recipes: e.recipeStore}, v)
	return mux
}

// call answers the workloads of a response, one or a page, to the user by their ids, and the
// number of statements that read a recipe table.
func (e *workloadEnv) call(t *testing.T, as requestctx.ActorUser, method, path string) (map[uuid.UUID]shown, int64) {
	t.Helper()
	body := ""
	if method == http.MethodPost {
		body = `{}`
	}
	req := httptest.NewRequestWithContext(actorContext(t.Context(), as.ID, as.Role), method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.statements.n.Store(0)
	e.rest().ServeHTTP(rec, req)
	statements := e.statements.n.Load()
	require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
	var page struct {
		Items []shown `json:"items"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	if page.Items == nil {
		page.Items = make([]shown, 1)
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page.Items[0]))
	}
	out := make(map[uuid.UUID]shown, len(page.Items))
	for _, v := range page.Items {
		out[v.ID] = v
	}
	return out, statements
}

// graphql answers what GraphQL shows of the workload of a node id, in the form of REST.
func (e *workloadEnv) graphql(t *testing.T, as requestctx.ActorUser, nodeID string, id uuid.UUID) shown {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": `{ node(id: "` + nodeID + `") {
		... on Session { ...s } ... on DeploymentRevision { ...d } ... on ModelRevision { ...m } } }
		fragment s on Session { recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields }
		fragment d on DeploymentRevision { recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields }
		fragment m on ModelRevision { recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields }`})
	require.NoError(t, err)
	got := e.post(t, as.ID, as.Role, string(body))
	var res struct {
		Data struct {
			Node struct {
				Recipe *struct {
					EntityID uuid.UUID `json:"entityId"`
				} `json:"recipe"`
				RecipeRevision, RecipeConfiguration *struct {
					FieldID uuid.UUID `json:"fieldId"`
				}
				RecipeChangedFields []string `json:"recipeChangedFields"`
			} `json:"node"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(got), &res))
	n := res.Data.Node
	out := shown{ID: id, ChangedFields: n.RecipeChangedFields}
	if n.Recipe != nil {
		out.RecipeID = &n.Recipe.EntityID
	}
	if n.RecipeRevision != nil {
		out.RevisionID = &n.RecipeRevision.FieldID
	}
	if n.RecipeConfiguration != nil {
		out.ConfigurationID = &n.RecipeConfiguration.FieldID
	}
	return out
}

func TestRESTShowsTheRecipeOfAWorkloadAsGraphQL(t *testing.T) {
	e := newWorkloadEnv(t)
	agent := "/v2/agents/" + uuid.Must(uuid.NewV7()).String() + "/sessions/search"
	deploymentSearch := "/v2/deployments/" + e.deploymentID.String() + "/revisions/search"
	modelSearch := "/v2/model-deployments/" + e.modelID.String() + "/revisions/search"
	session := "/v2/sessions/" + e.sessionIDs[0].String()
	revision := "/v2/deployment-revisions/" + e.revisionIDs[0].String()

	for _, c := range []struct {
		user entity.UserID
		role rbac.SystemRole
		// reads is whether the user has the READ of the recipes.
		reads bool
	}{{e.reader, rbac.User, true}, {e.other, rbac.User, false}} {
		as := requestctx.ActorUser{ID: c.user, Role: c.role}
		want := map[uuid.UUID]shown{}
		for i := range e.recipes {
			sid, did, mid := e.sessionIDs[i].UUID(), e.revisionIDs[i], e.modelRevisionIDs[i]
			want[sid] = e.graphql(t, as, e.sessions[i], sid)
			want[did] = e.graphql(t, as, compat.EncodeRelayID("DeploymentRevision", did), did)
			want[mid] = e.graphql(t, as, compat.EncodeRelayID("ModelRevision", mid), mid)
			require.Equal(t, c.reads, want[sid].RecipeID != nil)
			require.Equal(t, c.reads, want[did].ConfigurationID != nil)
			require.Equal(t, c.reads, want[mid].RevisionID != nil)
		}
		seen := map[uuid.UUID]bool{}
		check := func(method, path string) int64 {
			got, statements := e.call(t, as, method, path)
			require.NotEmpty(t, got)
			for id, v := range got {
				if w, ok := want[id]; ok {
					require.Equal(t, w, v, path)
					seen[id] = true
				}
			}
			return statements
		}
		one := check(http.MethodGet, session)
		require.Positive(t, one)
		require.Equal(t, one, check(http.MethodPost, agent))
		one = check(http.MethodGet, revision)
		require.Equal(t, one, check(http.MethodPost, deploymentSearch))
		check(http.MethodPost, modelSearch)
		require.Len(t, seen, len(want))
	}

	// The searches of every row, for a user that reads every recipe, read the recipes once.
	super := requestctx.ActorUser{ID: e.reader, Role: rbac.Superadmin}
	for one, all := range map[string]string{session: "/v2/sessions/search", revision: "/v2/deployment-revisions/search"} {
		_, want := e.call(t, super, http.MethodGet, one)
		got, statements := e.call(t, super, http.MethodPost, all)
		require.Equal(t, want, statements, all)
		var with int
		for _, v := range got {
			if v.RecipeID != nil {
				with++
			}
		}
		require.Equal(t, len(e.recipes), with, all)
	}

	got, statements := e.call(t, requestctx.ActorUser{ID: e.reader, Role: rbac.User}, http.MethodGet, "/v2/sessions/"+e.bareID.String())
	require.Equal(t, shown{ID: e.bareID.UUID(), ChangedFields: []string{}}, got[e.bareID.UUID()])
	require.Zero(t, statements)
}

// An older revision of a recipe and the rows under it are read by their node ids.
func TestNodesOfAnOlderRecipeRevision(t *testing.T) {
	e := newWorkloadEnv(t)
	first := e.recipes[0].Revision
	var support uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT id FROM recipe_device_supports WHERE revision_id = $1`, first.ID.UUID()).Scan(&support))
	ids := func(recipeID uuid.UUID) string {
		list, err := json.Marshal([]string{
			compat.EncodePairID("RecipeRevision", recipeID, first.ID.UUID()),
			compat.EncodePairID("RecipeConfiguration", recipeID, first.Configurations[0].ID.UUID()),
			compat.EncodePairID("RecipeDeviceSupport", recipeID, support),
		})
		require.NoError(t, err)
		return string(list)
	}
	read := func(user entity.UserID, recipeID uuid.UUID) string {
		body, err := json.Marshal(map[string]any{"query": `{ nodes(ids: ` + ids(recipeID) + `) {
			... on RecipeRevision { revisionNumber } ... on RecipeConfiguration { name }
			... on RecipeDeviceSupport { fieldId } } }`})
		require.NoError(t, err)
		return e.post(t, user, rbac.User, string(body))
	}
	const none = `{"data":{"nodes":[null,null,null]}}`
	require.JSONEq(t, `{"data":{"nodes":[{"revisionNumber":1},{"name":"alpha-recipe-cpu"},{"fieldId":"`+support.String()+`"}]}}`,
		read(e.reader, e.recipes[0].ID.UUID()))
	require.JSONEq(t, none, read(e.other, e.recipes[0].ID.UUID()))
	// A row is not a node of another recipe.
	require.JSONEq(t, none, read(e.reader, e.recipes[1].ID.UUID()))
}
