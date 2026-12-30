package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// activation is the activation time a response shows of one revision.
type activation struct {
	ID          uuid.UUID  `json:"id"`
	ActivatedAt *time.Time `json:"activated_at"`
}

// activations answers the activation times of a REST response, one revision or a page, by id.
func (e *workloadEnv) activations(t *testing.T, method, path string) map[uuid.UUID]*time.Time {
	t.Helper()
	body := ""
	if method == http.MethodPost {
		body = `{}`
	}
	req := httptest.NewRequestWithContext(actorContext(t.Context(), e.reader, rbac.User), method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.rest().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"activated_at"`)
	var page struct {
		Items []activation `json:"items"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	if page.Items == nil {
		page.Items = make([]activation, 1)
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page.Items[0]))
	}
	out := make(map[uuid.UUID]*time.Time, len(page.Items))
	for _, v := range page.Items {
		out[v.ID] = v.ActivatedAt
	}
	return out
}

// nodeActivations answers the activatedAt GraphQL shows of the nodes of ids, in their order.
func (e *workloadEnv) nodeActivations(t *testing.T, typeName string, ids ...uuid.UUID) []*time.Time {
	t.Helper()
	nodes := make([]string, len(ids))
	for i, id := range ids {
		nodes[i] = compat.EncodeRelayID(typeName, id)
	}
	list, err := json.Marshal(nodes)
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{"query": `{ nodes(ids: ` + string(list) + `) { ... on ` + typeName + ` { activatedAt } } }`})
	require.NoError(t, err)
	var res struct {
		Data struct {
			Nodes []struct {
				ActivatedAt *time.Time `json:"activatedAt"`
			} `json:"nodes"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(e.post(t, e.reader, rbac.User, string(body))), &res))
	require.Len(t, res.Data.Nodes, len(ids))
	out := make([]*time.Time, len(ids))
	for i, n := range res.Data.Nodes {
		out[i] = n.ActivatedAt
	}
	return out
}

func TestARevisionShowsTheTimeItBecameCurrentAndNullWhenItNeverDid(t *testing.T) {
	e := newWorkloadEnv(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	activated, never := e.revisionIDs[0], e.revisionIDs[1]
	_, err := e.pool.Exec(t.Context(), `UPDATE deployment_revisions SET activated_at = $2 WHERE id = $1`, activated, at)
	require.NoError(t, err)
	// The first two model revisions are those of the two deployment revisions; the third has none.
	for i, revision := range []uuid.UUID{activated, never} {
		_, err := e.pool.Exec(t.Context(), `UPDATE model_revisions SET deployment_revision_id = $2 WHERE id = $1`, e.modelRevisionIDs[i], revision)
		require.NoError(t, err)
	}
	check := func(got, unset *time.Time) {
		t.Helper()
		require.NotNil(t, got)
		require.True(t, got.Equal(at), "activated at %s, want %s", got, at)
		require.Nil(t, unset)
	}

	nodes := e.nodeActivations(t, "DeploymentRevision", activated, never)
	check(nodes[0], nodes[1])
	one := e.activations(t, http.MethodGet, "/v2/deployment-revisions/"+activated.String())
	unset := e.activations(t, http.MethodGet, "/v2/deployment-revisions/"+never.String())
	check(one[activated], unset[never])
	page := e.activations(t, http.MethodPost, "/v2/deployments/"+e.deploymentID.String()+"/revisions/search")
	check(page[activated], page[never])

	models := e.nodeActivations(t, "ModelRevision", e.modelRevisionIDs...)
	check(models[0], models[1])
	require.Nil(t, models[2])
	page = e.activations(t, http.MethodPost, "/v2/model-deployments/"+e.modelID.String()+"/revisions/search")
	require.Len(t, page, len(e.modelRevisionIDs))
	check(page[e.modelRevisionIDs[0]], page[e.modelRevisionIDs[1]])
	require.Nil(t, page[e.modelRevisionIDs[2]])
}
