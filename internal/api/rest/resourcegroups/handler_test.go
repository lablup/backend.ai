package resourcegroupsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	resourcegroupsrest "github.com/lablup/backend.ai/internal/api/rest/resourcegroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// fake is a resourcegroupapi.Ops that answers one resource group and records what it got.
type fake struct {
	rg        resourcegroup.ResourceGroup
	created   resourcegroup.CreateInput
	searched  resourcegroup.SearchInput
	purgeErr  error
	infoCalls int
	infoErr   error
}

func (f *fake) Create(_ context.Context, in resourcegroup.CreateInput) (resourcegroup.ResourceGroup, error) {
	f.created = in
	return f.rg, nil
}

func (f *fake) Get(context.Context, entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return f.rg, nil
}

func (f *fake) BulkGet(context.Context, []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{}, nil
}

func (f *fake) Update(context.Context, entity.ResourceGroupID, resourcegroup.UpdateInput) (resourcegroup.ResourceGroup, error) {
	return f.rg, nil
}

func (f *fake) PartialBulkUpdate(context.Context, []resourcegroup.UpdateItem) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{Successes: []resourcegroup.ResourceGroup{f.rg}}, nil
}

func (f *fake) Purge(context.Context, entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return f.rg, f.purgeErr
}

func (f *fake) PartialBulkPurge(context.Context, []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{Successes: []resourcegroup.ResourceGroup{f.rg}}, nil
}

func (f *fake) GlobalSearch(_ context.Context, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	f.searched = in
	return query.Result[resourcegroup.ResourceGroup]{Items: []resourcegroup.ResourceGroup{f.rg}, Total: 1}, nil
}

func (f *fake) GlobalAggregate(context.Context, resourcegroup.AggregateInput) (query.AggregateResult, error) {
	return query.AggregateResult{}, nil
}

func (f *fake) Info(_ context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error) {
	f.infoCalls++
	if f.infoErr != nil {
		return query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}, f.infoErr
	}
	out := query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}
	for _, id := range ids {
		out.Successes = append(out.Successes, resourcegroup.Info{ID: id, Capacity: []resourcegroup.Slot{{Name: "cpu", Quantity: "8"}}})
	}
	return out, nil
}

func newAPI(t *testing.T) (*http.ServeMux, *fake) {
	t.Helper()
	f := &fake{rg: resourcegroup.ResourceGroup{
		ID:                  entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())),
		Name:                "gpu",
		IsActive:            true,
		SchedulingProfileID: entity.NewID[entity.SchedulingProfileKind](uuid.Must(uuid.NewV7())),
		AllowedSessionTypes: []resourcegroup.SessionType{resourcegroup.SessionBatch},
		CreatedAt:           time.Now(),
		UpdatedAt:           time.Now(),
	}}
	mux := http.NewServeMux()
	resourcegroupsrest.Mount(mux, "/api", resourcegroupapi.Stores{ResourceGroups: f}, validate.New())
	return mux, f
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/resource-groups"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCreateAnswersTheResourcesOfTheGroup(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "", `{"name":"gpu","allowed_session_types":["batch"],"is_default":true}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if f.created.Name != "gpu" || f.created.IsDefault == nil || !*f.created.IsDefault || len(f.created.AllowedSessionTypes) != 1 {
		t.Errorf("input = %+v", f.created)
	}
	info, _ := body["resource_info"].(map[string]any)
	if capacity, _ := info["capacity"].([]any); len(capacity) != 1 {
		t.Errorf("resource_info = %v", body["resource_info"])
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAPI(t)
	for _, b := range []string{`{}`, `{"name":""}`, `{"name":"a","allowed_session_types":["system"]}`} {
		if status, _ := do(mux, http.MethodPost, "", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestSearchConvertsTheFilter(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/search", `{"filter":{"name":{"starts_with":"g"},"is_active":true},"limit":5,"order_by":[{"name":"asc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.searched
	if in.Filter.Name == nil || *in.Filter.Name.StartsWith != "g" || in.Filter.IsActive == nil || !*in.Filter.IsActive ||
		*in.Page.Limit != 5 || len(in.Order) != 1 || in.Order[0].Field != resourcegroup.OrderName {
		t.Errorf("input = %+v", in)
	}
}

func TestAggregateRejectsAGroupByABoolean(t *testing.T) {
	mux, _ := newAPI(t)
	if status, _ := do(mux, http.MethodPost, "/aggregate", `{"group_by":{"is_active":{}}}`); status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
	if status, _ := do(mux, http.MethodPost, "/aggregate", `{"group_by":{"scheduling_profile_id":{}}}`); status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
}

func TestPurgeAnswersAConflict(t *testing.T) {
	mux, f := newAPI(t)
	f.purgeErr = resourcegroup.PurgeBlocked()
	if status, _ := do(mux, http.MethodPost, "/"+f.rg.ID.String()+"/purge", ""); status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
	f.purgeErr = nil
	if status, _ := do(mux, http.MethodPost, "/"+f.rg.ID.String()+"/purge", ""); status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
}

func TestRelationOperationsAreNotImplemented(t *testing.T) {
	mux, _ := newAPI(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v2/domain-resource-groups/search", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", rec.Code)
	}
}

func TestPurgeAnswersWithoutReadingTheResources(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/"+f.rg.ID.String()+"/purge", "")
	if status != http.StatusOK || body["name"] != "gpu" {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	status, body = do(mux, http.MethodPost, "/partial-bulk-purge", `{"ids":["`+f.rg.ID.String()+`"]}`)
	if status != http.StatusOK {
		t.Fatalf("bulk status = %d, body = %v", status, body)
	}
	if f.infoCalls != 0 {
		t.Errorf("Info was called %d times by a purge, want 0", f.infoCalls)
	}
}

func TestRelationFiltersAreRejected(t *testing.T) {
	mux, f := newAPI(t)
	for _, rel := range []string{"domains", "projects", "users", "sessions", "deployments"} {
		filter := `{"` + rel + `":{"exists":true}}`
		for path, body := range map[string]string{
			"/search":    `{"filter":` + filter + `}`,
			"/aggregate": `{"filter":` + filter + `}`,
			"/search#or": `{"filter":{"OR":[` + filter + `]}}`,
		} {
			if status, _ := do(mux, http.MethodPost, strings.TrimSuffix(path, "#or"), body); status != http.StatusBadRequest {
				t.Errorf("%s on %s: status = %d, want 400", rel, path, status)
			}
		}
	}
	if f.searched.Filter.EntityID != nil {
		t.Errorf("a rejected filter reached the store: %+v", f.searched)
	}
}

func TestRelationFiltersAreRejectedUnderNotAndAnd(t *testing.T) {
	mux, _ := newAPI(t)
	rel := `{"users":{"exists":true}}`
	for path, body := range map[string]string{
		"/search":    `{"filter":{"NOT":[` + rel + `]}}`,
		"/aggregate": `{"filter":{"AND":[{"is_active":true},{"AND":[` + rel + `]}]}}`,
	} {
		if status, _ := do(mux, http.MethodPost, path, body); status != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", path, status)
		}
	}
}

func TestWriteAnswersWithEmptyResourcesWhenTheyCannotBeRead(t *testing.T) {
	mux, f := newAPI(t)
	f.infoErr = errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Forbidden)
	status, body := do(mux, http.MethodPost, "", `{"name":"gpu"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: status = %d, body = %v", status, body)
	}
	info, _ := body["resource_info"].(map[string]any)
	if capacity, _ := info["capacity"].([]any); len(capacity) != 0 {
		t.Errorf("resource_info = %v, want empty lists", body["resource_info"])
	}
	if status, _ := do(mux, http.MethodGet, "/"+f.rg.ID.String(), ""); status != http.StatusForbidden {
		t.Errorf("a read that cannot read the resources: status = %d, want 403", status)
	}
}
