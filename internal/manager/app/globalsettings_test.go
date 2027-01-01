package app_test

import (
	"net/http"
	"testing"

	"github.com/lablup/backend.ai/internal/manager/app"
)

const globalSettingsQuery = `{"query":"{ globalSettings { maxAccessTokenLifetimeDays updatedAt } }"}`

func TestASignedInUserReadsTheGlobalSettings(t *testing.T) {
	url := startedServer(t) + app.APIPrefix

	rest := as(t, "user").do(http.MethodGet, url+"/v2/global-settings", "")
	if rest.status != http.StatusOK || rest.body["max_access_token_lifetime_days"] != float64(365) {
		t.Fatalf("REST = %d %v, want 365 days", rest.status, rest.body)
	}
	gql := as(t, "user").do(http.MethodPost, url+"/admin/gql", globalSettingsQuery)
	data, _ := gql.body["data"].(map[string]any)
	got, _ := data["globalSettings"].(map[string]any)
	if gql.status != http.StatusOK || got["maxAccessTokenLifetimeDays"] != float64(365) || got["updatedAt"] == nil {
		t.Fatalf("GraphQL = %d %v, want 365 days", gql.status, gql.body)
	}
}
