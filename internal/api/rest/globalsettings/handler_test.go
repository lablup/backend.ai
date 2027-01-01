package globalsettingsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	globalsettingsrest "github.com/lablup/backend.ai/internal/api/rest/globalsettings"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
)

type fixed globalsettings.Settings

func (s fixed) Read(context.Context) (globalsettings.Settings, error) {
	return globalsettings.Settings(s), nil
}

func TestGetGlobalSettings(t *testing.T) {
	mux := http.NewServeMux()
	globalsettingsrest.Mount(mux, "/api", fixed{MaxAccessTokenLifetimeDays: 30, UpdatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}, validate.New())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/global-settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["max_access_token_lifetime_days"] != float64(30) || got["updated_at"] != "2027-01-01T00:00:00Z" || len(got) != 2 {
		t.Fatalf("body = %v, want 30 days at 2027-01-01T00:00:00Z", got)
	}
}
