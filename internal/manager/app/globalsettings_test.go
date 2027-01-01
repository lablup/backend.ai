package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/manager/app"
)

const globalSettingsQuery = `{"query":"{ globalSettings { maxAccessTokenLifetimeDays updatedAt } }"}`

func TestASignedInUserReadsTheGlobalSettings(t *testing.T) {
	t.Parallel()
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

const globalSettingsUpdate = `{"query":"mutation($input: UpdateGlobalSettingsInput!) { updateGlobalSettings(input: $input) { maxAccessTokenLifetimeDays } }","variables":{"input":%s}}`

// globalSettingsServer is a server with a superadmin, a user and a monitor.
type globalSettingsServer struct {
	url  string
	pool *pgxpool.Pool
}

func newGlobalSettingsServer(t *testing.T) globalSettingsServer {
	t.Helper()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	auth := ingressGatewayAuth{
		bearerAuth: bearerAuth{admin: seed.NewUser(t, pool, seed.User{Domain: domain}), user: seed.NewUser(t, pool, seed.User{Domain: domain})},
		monitor:    seed.NewUser(t, pool, seed.User{Domain: domain}),
	}
	return globalSettingsServer{url: startedServerAs(t, pool, auth) + app.APIPrefix, pool: pool}
}

func (s globalSettingsServer) patch(t *testing.T, token, body string) reply {
	t.Helper()
	return as(t, token).do(http.MethodPatch, s.url+"/v2/global-settings", body)
}

func (s globalSettingsServer) mutate(t *testing.T, token, input string) reply {
	t.Helper()
	return as(t, token).do(http.MethodPost, s.url+"/admin/gql", fmt.Sprintf(globalSettingsUpdate, input))
}

// wantDays reads the values through REST and GraphQL and compares the maximum.
func (s globalSettingsServer) wantDays(t *testing.T, want float64) {
	t.Helper()
	rest := as(t, "user").do(http.MethodGet, s.url+"/v2/global-settings", "")
	require.Equal(t, want, rest.body["max_access_token_lifetime_days"], "REST read: %v", rest.body)
	gql := as(t, "user").do(http.MethodPost, s.url+"/admin/gql", globalSettingsQuery)
	data, _ := gql.body["data"].(map[string]any)
	got, _ := data["globalSettings"].(map[string]any)
	require.Equal(t, want, got["maxAccessTokenLifetimeDays"], "GraphQL read: %v", gql.body)
}

// audits returns "<status> <description>" of the audit entries of the updates.
func (s globalSettingsServer) audits(t *testing.T) []string {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), `SELECT status || ' ' || description FROM audit_logs WHERE action_name = 'update_global_settings' ORDER BY id`)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

func gqlErrorCode(t *testing.T, r reply) string {
	t.Helper()
	errs, _ := r.body["errors"].([]any)
	require.NotEmpty(t, errs, "GraphQL: %v", r.body)
	return errs[0].(map[string]any)["extensions"].(map[string]any)["code"].(string)
}

func TestASuperadminUpdatesTheGlobalSettings(t *testing.T) {
	t.Parallel()
	s := newGlobalSettingsServer(t)

	rest := s.patch(t, "admin", `{"max_access_token_lifetime_days":1}`)
	require.Equal(t, http.StatusOK, rest.status, "%v", rest.body)
	require.Equal(t, float64(1), rest.body["max_access_token_lifetime_days"])
	s.wantDays(t, 1)

	gql := s.mutate(t, "admin", `{"maxAccessTokenLifetimeDays":3650}`)
	require.Nil(t, gql.body["errors"], "%v", gql.body)
	s.wantDays(t, 3650)

	for _, body := range []string{`{}`, `{"max_access_token_lifetime_days":null}`} {
		r := s.patch(t, "admin", body)
		require.Equal(t, http.StatusOK, r.status, "%s: %v", body, r.body)
		require.Equal(t, float64(3650), r.body["max_access_token_lifetime_days"], body)
	}
	for _, input := range []string{`{}`, `{"maxAccessTokenLifetimeDays":null}`} {
		r := s.mutate(t, "admin", input)
		require.Nil(t, r.body["errors"], "%s: %v", input, r.body)
	}
	s.wantDays(t, 3650)

	require.Equal(t, []string{
		"success Success (max_access_token_lifetime_days=1)",
		"success Success (max_access_token_lifetime_days=3650)",
		"success Success (no value)",
		"success Success (no value)",
		"success Success (no value)",
		"success Success (no value)",
	}, s.audits(t))
}

func TestAnUpdateOfTheGlobalSettingsOutOfRangeIsRefused(t *testing.T) {
	t.Parallel()
	s := newGlobalSettingsServer(t)
	for _, n := range []int{0, 3651} {
		r := s.patch(t, "admin", fmt.Sprintf(`{"max_access_token_lifetime_days":%d}`, n))
		require.Equal(t, http.StatusBadRequest, r.status, "%d: %v", n, r.body)
		gql := s.mutate(t, "admin", fmt.Sprintf(`{"maxAccessTokenLifetimeDays":%d}`, n))
		require.Equal(t, "request_validate_bad-request", gqlErrorCode(t, gql), "%d", n)
	}
	s.wantDays(t, 365)
}

func TestOnlyASuperadminUpdatesTheGlobalSettings(t *testing.T) {
	t.Parallel()
	s := newGlobalSettingsServer(t)
	for _, token := range []string{"user", "monitor"} {
		r := s.patch(t, token, `{"max_access_token_lifetime_days":30}`)
		require.Equal(t, http.StatusForbidden, r.status, "%s: %v", token, r.body)
		gql := s.mutate(t, token, `{"maxAccessTokenLifetimeDays":30}`)
		require.Equal(t, "global-settings_update_forbidden", gqlErrorCode(t, gql), token)
	}
	s.wantDays(t, 365)
	rows := s.audits(t)
	require.Len(t, rows, 4)
	for _, row := range rows {
		require.True(t, strings.HasPrefix(row, "denied ") && strings.HasSuffix(row, "(max_access_token_lifetime_days=30)"), row)
	}
}
