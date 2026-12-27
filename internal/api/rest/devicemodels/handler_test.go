package devicemodelsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/devicemodelapi"
	devicemodelsrest "github.com/lablup/backend.ai/internal/api/rest/devicemodels"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fake is an Ops that answers one device model and keeps the last search input.
type fake struct {
	devicemodelapi.Ops
	item     devicemodel.DeviceModel
	searched devicemodel.SearchInput
	updated  devicemodel.UpdateInput
	merged   devicemodel.MergeInput
}

func (f *fake) Get(context.Context, devicemodelentity.DeviceModelID) (devicemodel.DeviceModel, error) {
	return f.item, nil
}

func (f *fake) BulkGet(context.Context, []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	return query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]{}, nil
}

func (f *fake) GlobalSearch(_ context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	f.searched = in
	return query.Result[devicemodel.DeviceModel]{Items: []devicemodel.DeviceModel{f.item}, Total: 1}, nil
}

func (f *fake) PublicSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	return f.GlobalSearch(ctx, in)
}

func (f *fake) Update(_ context.Context, _ devicemodelentity.DeviceModelID, in devicemodel.UpdateInput) (devicemodel.DeviceModel, error) {
	f.updated = in
	return f.item, nil
}

func (f *fake) Merge(_ context.Context, in devicemodel.MergeInput) (devicemodel.DeviceModel, error) {
	f.merged = in
	return f.item, nil
}

func do(f *fake, method, path, body string) (int, map[string]any) {
	mux := http.NewServeMux()
	devicemodelsrest.Mount(mux, "/api", f, validate.New())
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/device-models"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestReads(t *testing.T) {
	id := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	f := &fake{item: devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "85899345920"}}

	status, body := do(f, http.MethodPost, "/public/search", `{"filter":{"display_name":{"starts_with":"H"}},"order_by":[{"display_name":"asc"}]}`)
	items, _ := body["items"].([]any)
	if status != http.StatusOK || len(items) != 1 || body["total_count"] != float64(1) {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if item, _ := items[0].(map[string]any); item["display_name"] != "H100" || item["memory"] != "85899345920" || item["vendor"] != nil {
		t.Errorf("item = %v", item)
	}
	if in := f.searched; in.Filter.DisplayName == nil || *in.Filter.DisplayName.StartsWith != "H" ||
		len(in.Order) != 1 || in.Order[0].Field != devicemodel.OrderDisplayName {
		t.Errorf("input = %+v", in)
	}

	status, _ = do(f, http.MethodPost, "/search", `{"filter":{"NOT":[{"generation":{"equals":"Ampere"}}]}}`)
	if status != http.StatusOK || len(f.searched.Filter.Not) != 1 || f.searched.Filter.Not[0].Generation == nil {
		t.Errorf("status = %d, input = %+v", status, f.searched)
	}

	status, body = do(f, http.MethodGet, "/"+id.UUID().String(), "")
	if status != http.StatusOK || body["id"] != id.UUID().String() {
		t.Errorf("status = %d, body = %v", status, body)
	}
}

func TestWrites(t *testing.T) {
	id := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	source := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	f := &fake{item: devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "1"}}

	status, _ := do(f, http.MethodPatch, "/"+id.UUID().String(), `{"vendor":null,"generation":"Hopper"}`)
	if status != http.StatusOK || f.updated.DisplayName != nil || !f.updated.Vendor.IsNull() || f.updated.Generation != patch.Set("Hopper") {
		t.Errorf("status = %d, input = %+v", status, f.updated)
	}
	status, _ = do(f, http.MethodPatch, "/"+id.UUID().String(), `{"display_name":""}`)
	if status != http.StatusBadRequest {
		t.Errorf("empty name = %d, want 400", status)
	}
	status, _ = do(f, http.MethodPost, "/merge", `{"target_id":"`+id.UUID().String()+`","source_id":"`+source.UUID().String()+`"}`)
	if status != http.StatusOK || f.merged != (devicemodel.MergeInput{TargetID: id, SourceID: source}) {
		t.Errorf("status = %d, input = %+v", status, f.merged)
	}
}
