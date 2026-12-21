package modelcardsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/modelcardapi"
	modelcardsrest "github.com/lablup/backend.ai/internal/api/rest/modelcards"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fake answers the operations a test sets; the rest are nil and a call to one panics.
type fake struct {
	modelcardapi.Ops
	createErr error
	getErr    error
	created   modelcard.CreateInput
	scopes    []modelcard.Scope
	available entity.ModelCardID
}

func (f *fake) Create(_ context.Context, in modelcard.CreateInput) (modelcard.ModelCard, error) {
	f.created = in
	return modelcard.ModelCard{ID: entity.NewID[entity.ModelCardKind](uuid.Must(uuid.NewV7())), Name: in.Name, ProjectID: in.ProjectID, VFolderID: in.VFolderID, AccessLevel: modelcard.AccessInternal}, f.createErr
}

func (f *fake) Get(context.Context, entity.ModelCardID) (modelcard.ModelCard, error) {
	return modelcard.ModelCard{}, f.getErr
}

func (f *fake) ListUnder(ctx context.Context, scope modelcard.Scope, in modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	return f.ScopedSearch(ctx, []modelcard.Scope{scope}, in)
}

func (f *fake) ScopedSearch(_ context.Context, scopes []modelcard.Scope, _ modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	f.scopes = scopes
	return query.Result[modelcard.ModelCard]{Items: []modelcard.ModelCard{{Name: "one"}}, Total: 1}, nil
}

func (f *fake) AvailablePresets(_ context.Context, id entity.ModelCardID, _ deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	f.available = id
	return query.Result[deploymentrevisionpreset.Preset]{Items: []deploymentrevisionpreset.Preset{{Name: "small", ClusterMode: deploymentrevisionpreset.ClusterSingleNode}}, Total: 1}, nil
}

func newAPI(f *fake) *http.ServeMux {
	mux := http.NewServeMux()
	modelcardsrest.Mount(mux, "/api", f, validate.New())
	return mux
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/model-cards"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func create(project, folder uuid.UUID) string {
	return `{"project_id":"` + project.String() + `","vfolder_id":"` + folder.String() + `","name":"card"}`
}

func TestCreateAnswers201(t *testing.T) {
	f := &fake{}
	status, body := do(newAPI(f), http.MethodPost, "", create(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())))
	if status != http.StatusCreated || body["name"] != "card" || f.created.Name != "card" {
		t.Fatalf("status = %d, body = %v", status, body)
	}
}

func TestCreateWithATakenNameAnswers409(t *testing.T) {
	f := &fake{createErr: errcode.NewEntity(modelcard.Type(), errcode.Create, errcode.Conflict)}
	if status, _ := do(newAPI(f), http.MethodPost, "", create(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))); status != http.StatusConflict {
		t.Fatalf("status = %d, want 409", status)
	}
}

func TestGetOfAnotherProjectAnswers403(t *testing.T) {
	f := &fake{getErr: errcode.NewEntity(modelcard.Type(), errcode.Read, errcode.Forbidden)}
	if status, _ := do(newAPI(f), http.MethodGet, "/"+uuid.Must(uuid.NewV7()).String(), ""); status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	for _, b := range []string{`{}`, `{"name":"","project_id":"` + uuid.Must(uuid.NewV7()).String() + `","vfolder_id":"` + uuid.Must(uuid.NewV7()).String() + `"}`} {
		if status, _ := do(newAPI(&fake{}), http.MethodPost, "", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestScopedSearchConvertsTheScope(t *testing.T) {
	f := &fake{}
	project := uuid.Must(uuid.NewV7())
	status, body := do(newAPI(f), http.MethodPost, "/scoped/search", `{"scope":{"project_ids":["`+project.String()+`"]},"limit":5}`)
	if status != http.StatusOK || len(f.scopes) != 1 {
		t.Fatalf("status = %d, body = %v, scopes = %v", status, body, f.scopes)
	}
	if items, _ := body["items"].([]any); len(items) != 1 {
		t.Fatalf("body = %v", body)
	}
}

func TestAvailablePresetsAnswersThePresets(t *testing.T) {
	f := &fake{}
	id := uuid.Must(uuid.NewV7())
	status, body := do(newAPI(f), http.MethodPost, "/"+id.String()+"/available-presets/search", `{}`)
	if status != http.StatusOK || f.available.UUID() != id {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["cluster_mode"] != "single_node" {
		t.Fatalf("body = %v", body)
	}
}
