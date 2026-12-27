package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/devicemodelapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deviceModels is an Ops that answers one device model and keeps the last search input.
type deviceModels struct {
	devicemodelapi.Ops
	item     devicemodel.DeviceModel
	searched devicemodel.SearchInput
	updated  devicemodel.UpdateInput
	merged   devicemodel.MergeInput
}

func (f *deviceModels) Get(context.Context, devicemodelentity.DeviceModelID) (devicemodel.DeviceModel, error) {
	return f.item, nil
}

func (f *deviceModels) BulkGet(context.Context, []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	return query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]{Successes: []devicemodel.DeviceModel{f.item}}, nil
}

func (f *deviceModels) GlobalSearch(_ context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	f.searched = in
	return query.Result[devicemodel.DeviceModel]{Items: []devicemodel.DeviceModel{f.item}, Total: 1}, nil
}

func (f *deviceModels) PublicSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	return f.GlobalSearch(ctx, in)
}

func (f *deviceModels) Update(_ context.Context, _ devicemodelentity.DeviceModelID, in devicemodel.UpdateInput) (devicemodel.DeviceModel, error) {
	f.updated = in
	return f.item, nil
}

func (f *deviceModels) Merge(_ context.Context, in devicemodel.MergeInput) (devicemodel.DeviceModel, error) {
	f.merged = in
	return f.item, nil
}

func postDeviceModels(t *testing.T, ops *deviceModels, q string) response {
	t.Helper()
	root := &resolver.Resolver{}
	root.UseDeviceModels(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": q})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func TestDeviceModelReads(t *testing.T) {
	id := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	ops := &deviceModels{item: devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "85899345920"}}

	r := postDeviceModels(t, ops, `query { publicDeviceModels(filter: {displayName: {contains: "H1"}}, orderBy: [{updatedAt: ASC}]) { totalCount items { displayName vendor generation memory } } }`)
	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["publicDeviceModels"]), `"displayName":"H100","vendor":null,"generation":null,"memory":"85899345920"`) {
		t.Fatalf("data = %s, errors = %+v", r.Data["publicDeviceModels"], r.Errors)
	}
	if in := ops.searched; in.Filter.DisplayName == nil || *in.Filter.DisplayName.Contains != "H1" ||
		len(in.Order) != 1 || in.Order[0].Field != devicemodel.OrderUpdatedAt || in.Order[0].Direction != query.Asc {
		t.Errorf("input = %+v", in)
	}

	r = postDeviceModels(t, ops, `query { adminDeviceModels(filter: {OR: [{vendor: {equals: "nvidia"}}]}) { totalCount } deviceModel(id: "`+id.UUID().String()+`") { entityId displayName } }`)
	if len(r.Errors) != 0 || len(ops.searched.Filter.Or) != 1 || ops.searched.Filter.Or[0].Vendor == nil ||
		!strings.Contains(string(r.Data["deviceModel"]), id.UUID().String()) {
		t.Errorf("data = %s, input = %+v, errors = %+v", r.Data["deviceModel"], ops.searched, r.Errors)
	}
}

func TestDeviceModelWrites(t *testing.T) {
	id := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	source := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	ops := &deviceModels{item: devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "1"}}

	r := postDeviceModels(t, ops, `mutation { updateDeviceModel(id: "`+id.UUID().String()+`", input: {vendor: null, generation: "Hopper"}) { displayName } }`)
	if len(r.Errors) != 0 || ops.updated.DisplayName != nil || !ops.updated.Vendor.IsNull() || ops.updated.Generation != patch.Set("Hopper") {
		t.Errorf("input = %+v, errors = %+v", ops.updated, r.Errors)
	}
	r = postDeviceModels(t, ops, `mutation { mergeDeviceModels(input: {targetId: "`+id.UUID().String()+`", sourceId: "`+source.UUID().String()+`"}) { displayName } }`)
	if len(r.Errors) != 0 || ops.merged != (devicemodel.MergeInput{TargetID: id, SourceID: source}) {
		t.Errorf("input = %+v, errors = %+v", ops.merged, r.Errors)
	}
}
