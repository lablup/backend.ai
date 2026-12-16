package deploymentrevisionpresetsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
	deploymentrevisionpresetsrest "github.com/lablup/backend.ai/internal/api/rest/deploymentrevisionpresets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fake answers the operations a test sets; the rest are nil and a call to one panics.
type fake struct {
	deploymentrevisionpresetapi.Ops
	created  deploymentrevisionpreset.CreateInput
	public   deploymentrevisionpreset.SearchInput
	searched bool
}

func (f *fake) Create(_ context.Context, in deploymentrevisionpreset.CreateInput) (deploymentrevisionpreset.Preset, error) {
	f.created = in
	return deploymentrevisionpreset.Preset{
		ID: entity.NewID[entity.DeploymentPresetKind](uuid.Must(uuid.NewV7())), Name: in.Name, Rank: 100,
		ClusterMode: deploymentrevisionpreset.ClusterSingleNode, Slots: in.Slots,
	}, nil
}

func (f *fake) PublicSearch(_ context.Context, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	f.public, f.searched = in, true
	return query.Result[deploymentrevisionpreset.Preset]{Items: []deploymentrevisionpreset.Preset{{Name: "small"}}, Total: 1}, nil
}

func do(f *fake, method, path, body string) (int, map[string]any) {
	mux := http.NewServeMux()
	deploymentrevisionpresetsrest.Mount(mux, "/api", f, validate.New())
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/deployment-revision-presets"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestAdminCreateAnswers201(t *testing.T) {
	f := &fake{}
	body := `{"runtime_variant_id":"` + uuid.Must(uuid.NewV7()).String() + `","image_id":"` + uuid.Must(uuid.NewV7()).String() + `","name":"small","resource_slots":[{"slot_name":"cpu","quantity":"4"}]}`
	status, out := do(f, http.MethodPost, "", body)
	if status != http.StatusCreated || out["name"] != "small" || len(f.created.Slots) != 1 || f.created.Slots[0].Quantity != "4" {
		t.Fatalf("status = %d, body = %v, input = %+v", status, out, f.created)
	}
}

func TestAdminCreateRejectsAnInvalidBody(t *testing.T) {
	if status, _ := do(&fake{}, http.MethodPost, "", `{"name":""}`); status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
}

func TestPublicSearchConvertsTheFilter(t *testing.T) {
	f := &fake{}
	status, out := do(f, http.MethodPost, "/public/search", `{"filter":{"name":{"starts_with":"s"}},"limit":5}`)
	if status != http.StatusOK || !f.searched || f.public.Filter.Name == nil || *f.public.Filter.Name.StartsWith != "s" {
		t.Fatalf("status = %d, body = %v, input = %+v", status, out, f.public)
	}
	if items, _ := out["items"].([]any); len(items) != 1 {
		t.Fatalf("body = %v", out)
	}
}
