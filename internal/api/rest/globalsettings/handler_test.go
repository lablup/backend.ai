package globalsettingsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	globalsettingsrest "github.com/lablup/backend.ai/internal/api/rest/globalsettings"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

type fixed globalsettings.Settings

func (s fixed) Read(context.Context) (globalsettings.Settings, error) {
	return globalsettings.Settings(s), nil
}

func (s fixed) Update(context.Context, globalsettings.UpdateInput) (globalsettings.Settings, error) {
	return globalsettings.Settings(s), nil
}

// recording keeps the input of each update.
type recording struct {
	fixed
	inputs []globalsettings.UpdateInput
}

func (r *recording) Update(_ context.Context, in globalsettings.UpdateInput) (globalsettings.Settings, error) {
	r.inputs = append(r.inputs, in)
	return globalsettings.Settings(r.fixed), nil
}

func TestUpdateGlobalSettingsChecksAndConvertsTheInput(t *testing.T) {
	ops := &recording{fixed: fixed{MaxAccessTokenLifetimeDays: 30}}
	mux := http.NewServeMux()
	globalsettingsrest.Mount(mux, "/api", ops, validate.New())
	for _, tc := range []struct {
		body   string
		status int
		want   globalsettings.UpdateInput
	}{
		{`{"max_access_token_lifetime_days":1}`, http.StatusOK, globalsettings.UpdateInput{MaxAccessTokenLifetimeDays: patch.Set(1)}},
		{`{"max_access_token_lifetime_days":3650}`, http.StatusOK, globalsettings.UpdateInput{MaxAccessTokenLifetimeDays: patch.Set(3650)}},
		{`{}`, http.StatusOK, globalsettings.UpdateInput{}},
		{`{"max_access_token_lifetime_days":null}`, http.StatusOK, globalsettings.UpdateInput{}},
		{`{"max_access_token_lifetime_days":0}`, http.StatusBadRequest, globalsettings.UpdateInput{}},
		{`{"max_access_token_lifetime_days":3651}`, http.StatusBadRequest, globalsettings.UpdateInput{}},
	} {
		ops.inputs = nil
		req := httptest.NewRequest(http.MethodPatch, "/api/v2/global-settings", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: status = %d, want %d: %s", tc.body, rec.Code, tc.status, rec.Body)
			continue
		}
		if tc.status != http.StatusOK {
			if len(ops.inputs) != 0 {
				t.Errorf("%s: the update ran with %+v", tc.body, ops.inputs)
			}
			continue
		}
		if len(ops.inputs) != 1 || ops.inputs[0] != tc.want {
			t.Errorf("%s: inputs = %+v, want %+v", tc.body, ops.inputs, tc.want)
		}
	}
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
