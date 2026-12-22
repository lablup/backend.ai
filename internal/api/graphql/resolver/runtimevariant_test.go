package resolver_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// fakeVariants answers the runtime variant operations from memory and records the inputs.
type fakeVariants struct {
	runtimevariantapi.VariantOps
	row     runtimevariant.Variant
	created []runtimevariant.VariantCreateInput
	updated []runtimevariant.VariantUpdateInput
}

func (f *fakeVariants) Create(_ context.Context, in runtimevariant.VariantCreateInput) (runtimevariant.Variant, error) {
	f.created = append(f.created, in)
	v := f.row
	v.MetricsEndpoint = in.MetricsEndpoint
	return v, nil
}

func (f *fakeVariants) Update(_ context.Context, _ entity.RuntimeVariantID, in runtimevariant.VariantUpdateInput) (runtimevariant.Variant, error) {
	f.updated = append(f.updated, in)
	return f.row, nil
}

func variantHandler(t *testing.T, ops *fakeVariants) http.Handler {
	t.Helper()
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseRuntimeVariants(ops)
	return resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
}

func TestRuntimeVariantMetricsEndpoint(t *testing.T) {
	ops := &fakeVariants{row: runtimevariant.Variant{
		ID: entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7())), Name: "vllm",
		DefaultModelDefinition: []byte(`{}`), CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(1, 0),
		MetricsEndpoint: &metricsendpoint.Endpoint{Port: 9100, Path: "/metrics"},
	}}
	h := variantHandler(t, ops)
	out := postDeployment(t, h, `mutation { adminCreateRuntimeVariant(input: {name: "tgi", metricsEndpoint: {port: 9100, path: "/m"}}) { metricsEndpoint { port path } } }`, nil)
	if out["errors"] != nil {
		t.Fatalf("create: %v", out["errors"])
	}
	got := out["data"].(map[string]any)["adminCreateRuntimeVariant"].(map[string]any)["metricsEndpoint"].(map[string]any)
	if got["port"] != float64(9100) || got["path"] != "/m" {
		t.Errorf("answered = %v", got)
	}
	update := `mutation($id: UUID!) { updateRuntimeVariant(id: $id, input: {`
	for _, input := range []string{`metricsEndpoint: {port: 9200, path: "/n"}`, "metricsEndpoint: null", `name: "x"`} {
		out = postDeployment(t, h, update+input+`}) { name } }`, map[string]any{"id": ops.row.ID.String()})
		if out["errors"] != nil {
			t.Fatalf("update %s: %v", input, out["errors"])
		}
	}
	if m, ok := ops.updated[0].MetricsEndpoint.Get(); !ok || m.Port != 9200 || m.Path != "/n" {
		t.Errorf("set = %+v %v", m, ok)
	}
	if !ops.updated[1].MetricsEndpoint.IsNull() || !ops.updated[2].MetricsEndpoint.IsOmitted() {
		t.Errorf("null and left out = %+v", ops.updated[1:])
	}
}
