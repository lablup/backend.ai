package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The API has no issue or purge of the old tokens of a deployment: tokens are of ingresses.
func TestServerHasNoDeploymentTokenWrite(t *testing.T) {
	t.Parallel()
	f := newAccessTokenFixture(t)
	id := uuid.Must(uuid.NewV7()).String()
	post := func(path, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer admin")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		var raw json.RawMessage
		if res.StatusCode == http.StatusOK {
			require.NoError(t, json.NewDecoder(res.Body).Decode(&raw))
		}
		return res.StatusCode, raw
	}
	for _, path := range []string{
		"/v2/deployments/" + id + "/access-tokens",
		"/v2/deployment-access-tokens/" + id + "/purge",
		"/v2/deployment-access-tokens/partial-bulk-purge",
	} {
		status, _ := post(path, `{}`)
		require.Equal(t, http.StatusNotFound, status, path)
	}
	status, raw := post("/admin/gql", `{"query":"{ __schema { mutationType { fields { name } } } }"}`)
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, string(raw), `"createIngressAccessToken"`)
	for _, name := range []string{"createDeploymentAccessToken", "purgeDeploymentAccessToken", "partialBulkPurgeDeploymentAccessToken"} {
		require.NotContains(t, string(raw), `"`+name+`"`)
	}
}
