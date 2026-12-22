package runtimevariantsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	runtimevariantsrest "github.com/lablup/backend.ai/internal/api/rest/runtimevariants"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// variantOps answers the operations of the runtime variant a request reaches. The embedded
// interface makes a call to any other operation panic, so a route that reaches one is seen.
type variantOps struct {
	runtimevariantapi.VariantOps
	variant runtimevariant.Variant
	// inputs records the create and update inputs; nil records none.
	inputs *variantInputs
}

type variantInputs struct {
	created []runtimevariant.VariantCreateInput
	updated []runtimevariant.VariantUpdateInput
}

func (o variantOps) Create(_ context.Context, in runtimevariant.VariantCreateInput) (runtimevariant.Variant, error) {
	if o.inputs != nil {
		o.inputs.created = append(o.inputs.created, in)
	}
	v := o.variant
	v.Name = in.Name
	v.MetricsEndpoint = in.MetricsEndpoint
	return v, nil
}

func (o variantOps) Get(context.Context, entity.RuntimeVariantID) (runtimevariant.Variant, error) {
	return o.variant, nil
}

func (o variantOps) PublicSearch(context.Context, runtimevariant.VariantSearchInput) (query.Result[runtimevariant.Variant], error) {
	return query.Result[runtimevariant.Variant]{Items: []runtimevariant.Variant{o.variant}, Total: 1}, nil
}

func (o variantOps) GlobalSearch(context.Context, runtimevariant.VariantSearchInput) (query.Result[runtimevariant.Variant], error) {
	return query.Result[runtimevariant.Variant]{Items: []runtimevariant.Variant{o.variant}, Total: 1}, nil
}

func (o variantOps) Update(_ context.Context, _ entity.RuntimeVariantID, in runtimevariant.VariantUpdateInput) (runtimevariant.Variant, error) {
	if o.inputs != nil {
		o.inputs.updated = append(o.inputs.updated, in)
	}
	return o.variant, nil
}

func (o variantOps) Purge(context.Context, entity.RuntimeVariantID) (runtimevariant.Variant, error) {
	return o.variant, nil
}

type presetOps struct {
	runtimevariantapi.PresetOps
	preset runtimevariant.Preset
}

func (o presetOps) Create(context.Context, runtimevariant.PresetCreateInput) (runtimevariant.Preset, error) {
	return o.preset, nil
}

func (o presetOps) Get(context.Context, entity.RuntimeVariantPresetID) (runtimevariant.Preset, error) {
	return o.preset, nil
}

func (o presetOps) PublicSearch(context.Context, runtimevariant.PresetSearchInput) (query.Result[runtimevariant.Preset], error) {
	return query.Result[runtimevariant.Preset]{Items: []runtimevariant.Preset{o.preset}, Total: 1}, nil
}

func (o presetOps) ListByVariant(_ context.Context, in runtimevariant.VariantListInput) (runtimevariant.VariantLists, error) {
	var out runtimevariant.VariantLists
	for _, id := range in.Variants {
		out.Successes = append(out.Successes, runtimevariant.VariantList{
			VariantID: id,
			Page:      query.Result[runtimevariant.Preset]{Items: []runtimevariant.Preset{o.preset}, Total: 1},
		})
	}
	return out, nil
}

// fixture is the mux with the rows its fake operations answer.
type fixture struct {
	inputs  *variantInputs
	mux     *http.ServeMux
	variant runtimevariant.Variant
	preset  runtimevariant.Preset
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	now := time.Now()
	variant := runtimevariant.Variant{
		ID: entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7())), Name: "vllm",
		DefaultModelDefinition: []byte(`{}`), CreatedAt: now, UpdatedAt: now,
	}
	preset := runtimevariant.Preset{
		ID: entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7())), RuntimeVariantID: variant.ID, Name: "dtype",
		Rank: 100, Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueStr, Key: "--dtype",
		UIOption: []byte(`{"ui_type":"checkbox"}`), CreatedAt: now, UpdatedAt: now,
	}
	inputs := &variantInputs{}
	mux := http.NewServeMux()
	runtimevariantsrest.Mount(mux, "/api", runtimevariantsrest.Ops{
		Variants: variantOps{variant: variant, inputs: inputs}, Presets: presetOps{preset: preset},
	}, validate.New())
	return fixture{mux: mux, variant: variant, preset: preset, inputs: inputs}
}

// request is a request of a test.
type request struct{ method, path, body string }

func (f fixture) do(t *testing.T, r request) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), r.method, "/api"+r.path, strings.NewReader(r.body))
	if r.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("body %q is not JSON: %v", rec.Body, err)
		}
	}
	return rec.Code, out
}

// TestRoutesAreServed checks that each route the tag defines reaches a handler: none answers 404
// or not implemented.
func TestRoutesAreServed(t *testing.T) {
	f := newFixture(t)
	v, p := f.variant.ID.UUID().String(), f.preset.ID.UUID().String()
	cases := []struct {
		name string
		req  request
		want int
	}{
		{"create a runtime variant", request{http.MethodPost, "/v2/runtime-variants", `{"name":"sglang"}`}, http.StatusCreated},
		{"get a runtime variant", request{http.MethodGet, "/v2/runtime-variants/" + v, ""}, http.StatusOK},
		{"public search of the runtime variants", request{http.MethodPost, "/v2/runtime-variants/public/search", `{}`}, http.StatusOK},
		{"admin search of the runtime variants", request{http.MethodPost, "/v2/runtime-variants/search", `{"filter":{"presets":{"exists":true}}}`}, http.StatusOK},
		{"update a runtime variant", request{http.MethodPatch, "/v2/runtime-variants/" + v, `{"description":null}`}, http.StatusOK},
		{"purge a runtime variant", request{http.MethodPost, "/v2/runtime-variants/" + v + "/purge", ""}, http.StatusOK},
		{"search the presets of a runtime variant", request{http.MethodPost, "/v2/runtime-variants/" + v + "/presets/search", `{}`}, http.StatusOK},
		{"create a preset", request{http.MethodPost, "/v2/runtime-variant-presets",
			`{"runtime_variant_id":"` + v + `","name":"dtype","key":"--dtype","preset_target":"args","value_type":"str","ui_option":{"ui_type":"checkbox"}}`}, http.StatusCreated},
		{"get a preset", request{http.MethodGet, "/v2/runtime-variant-presets/" + p, ""}, http.StatusOK},
		{"public search of the presets", request{http.MethodPost, "/v2/runtime-variant-presets/public/search", `{"filter":{"runtime_version":"0.9.0"}}`}, http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := f.do(t, c.req)
			if status != c.want {
				t.Fatalf("status = %d, want %d, body %v", status, c.want, body)
			}
			if body["error_code"] != nil {
				t.Fatalf("error %v", body)
			}
		})
	}
}

func TestResponseShapes(t *testing.T) {
	f := newFixture(t)
	status, body := f.do(t, request{http.MethodPost, "/v2/runtime-variants/public/search", `{}`})
	items, _ := body["items"].([]any)
	if status != http.StatusOK || len(items) != 1 || body["total_count"] != float64(1) {
		t.Fatalf("public search = %d %v", status, body)
	}
	if got := items[0].(map[string]any)["id"]; got != f.variant.ID.UUID().String() {
		t.Errorf("id = %v", got)
	}
	status, body = f.do(t, request{http.MethodPost, "/v2/runtime-variants/" + f.variant.ID.UUID().String() + "/presets/search", `{}`})
	items, _ = body["items"].([]any)
	if status != http.StatusOK || len(items) != 1 {
		t.Fatalf("presets of a runtime variant = %d %v", status, body)
	}
	first := items[0].(map[string]any)
	if first["id"] != f.preset.ID.UUID().String() || first["preset_target"] != "args" || first["value_type"] != "str" || first["rank"] != float64(100) {
		t.Errorf("preset = %v", first)
	}
	if ui, _ := first["ui_option"].(map[string]any); ui["ui_type"] != "checkbox" {
		t.Errorf("ui_option = %v", first["ui_option"])
	}
}

func TestBadBodyIsRefused(t *testing.T) {
	f := newFixture(t)
	if status, _ := f.do(t, request{http.MethodPost, "/v2/runtime-variants", `{"name":""}`}); status != http.StatusBadRequest {
		t.Errorf("an empty name = %d, want 400", status)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	f := newFixture(t)
	url := "/v2/runtime-variants/" + f.variant.ID.UUID().String()
	status, got := f.do(t, request{http.MethodPost, "/v2/runtime-variants", `{"name":"tgi","metrics_endpoint":{"port":9100,"path":"/metrics"}}`})
	if m, _ := got["metrics_endpoint"].(map[string]any); status != http.StatusCreated || m["port"] != float64(9100) || m["path"] != "/metrics" {
		t.Fatalf("create = %d %v", status, got)
	}
	if status, got := f.do(t, request{http.MethodGet, url, ""}); status != http.StatusOK || got["metrics_endpoint"] != nil {
		t.Fatalf("get with none = %d %v", status, got)
	}
	for _, body := range []string{`{"metrics_endpoint":{"port":9100,"path":"/m"}}`, `{"metrics_endpoint":null}`, `{"name":"x"}`} {
		if status, got := f.do(t, request{http.MethodPatch, url, body}); status != http.StatusOK {
			t.Fatalf("update %s = %d %v", body, status, got)
		}
	}
	if m, ok := f.inputs.updated[0].MetricsEndpoint.Get(); !ok || m.Port != 9100 || m.Path != "/m" {
		t.Errorf("set = %+v %v", m, ok)
	}
	if !f.inputs.updated[1].MetricsEndpoint.IsNull() || !f.inputs.updated[2].MetricsEndpoint.IsOmitted() {
		t.Errorf("null and left out = %+v", f.inputs.updated[1:])
	}
}
