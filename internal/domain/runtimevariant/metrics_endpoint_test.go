package runtimevariant_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

func TestMetricsEndpointInputs(t *testing.T) {
	for name, tt := range map[string]struct {
		endpoint metricsendpoint.Endpoint
		ok       bool
	}{
		"valid":         {metricsendpoint.Endpoint{Port: 9100, Path: "/metrics"}, true},
		"no port":       {metricsendpoint.Endpoint{Path: "/metrics"}, false},
		"no path":       {metricsendpoint.Endpoint{Port: 9100}, false},
		"a port beyond": {metricsendpoint.Endpoint{Port: 70000, Path: "/metrics"}, false},
		"a long path":   {metricsendpoint.Endpoint{Port: 9100, Path: strings.Repeat("a", metricsendpoint.MaxPathLength+1)}, false},
	} {
		create := runtimevariant.VariantCreateInput{Name: "a", MetricsEndpoint: &tt.endpoint}.Validate()
		update := runtimevariant.VariantUpdateInput{MetricsEndpoint: patch.Set(tt.endpoint)}.Validate()
		for _, err := range []error{create, update} {
			if kind, _ := errcode.KindOf(err); tt.ok && err != nil || !tt.ok && kind != errcode.InvalidInput {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if (runtimevariant.VariantUpdateInput{MetricsEndpoint: patch.Null[metricsendpoint.Endpoint]()}).IsEmpty() {
		t.Error("clearing the endpoint is a change")
	}
}
