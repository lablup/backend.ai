package deployment_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

const variantDefault = `{"models": [{"name": "m", "service": {"port": 8000, "health_check": {"enable": true, "path": "/health", "interval": 10.0, "max_retries": 10, "initial_delay": 1800.0}}}]}`

func serving(port int32, check *deployment.HealthCheck) deployment.Serving {
	return deployment.Serving{Ports: []deployment.Port{{Port: port, Protocol: deployment.PortPreopen}}, HealthCheck: check}
}

func check(port int32, path string, initialDelay float64) *deployment.HealthCheck {
	return &deployment.HealthCheck{
		Port: port, Path: path, Interval: 10, MaxRetries: 10, InitialDelay: initialDelay,
		MaxWaitTime: deployment.DefaultHealthCheckMaxWaitTime, ExpectedStatusCode: deployment.DefaultHealthCheckExpectedStatusCode,
	}
}

// The override is over the stored definition, which is over the default, value by value.
func TestServingOfMerges(t *testing.T) {
	for name, tt := range map[string]struct {
		stored, override string
		want             deployment.Serving
	}{
		"the default alone": {"", "", serving(8000, check(8000, "/health", 1800))},
		"the override port": {"", `{"models": [{"service": {"port": 9000}}]}`, serving(9000, check(9000, "/health", 1800))},
		"the stored under the override": {
			`{"models": [{"service": {"port": 8100, "health_check": {"enable": true, "path": "/stored"}}}]}`,
			`{"models": [{"service": {"health-check": {"initial-delay": 5}}}]}`, serving(8100, check(8100, "/stored", 5)),
		},
		"a null does not override": {"", `{"models": [{"service": {"port": null, "health_check": null}}]}`, serving(8000, check(8000, "/health", 1800))},
		"disabled by the override": {"", `{"models": [{"service": {"health_check": {"enable": false}}}]}`, serving(8000, nil)},
		"a stored check without enable is off": {
			`{"models": [{"service": {"port": 8100, "health_check": {"path": "/stored"}}}]}`, "", serving(8100, nil),
		},
		"null layers": {"null", "null", serving(8000, check(8000, "/health", 1800))},
	} {
		layers, ok := deployment.PortlessRevision{Default: json.RawMessage(variantDefault), Stored: json.RawMessage(tt.stored), Override: json.RawMessage(tt.override)}.Layers()
		got, err := deployment.ServingOf(layers...)
		if !ok || err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v %v, want %+v", name, got, err, tt.want)
		}
	}
}

func TestServingOfModelsAndErrors(t *testing.T) {
	two, err := deployment.ServingOf(deployment.DefinitionLayer{Raw: json.RawMessage(`{"models": [{"service": {"port": 80}}, {"service": {"port": 90}}, {"service": {"port": 80}}, {}]}`)})
	if err != nil || len(two.Ports) != 2 || two.Ports[1].Port != 90 || two.HealthCheck != nil {
		t.Errorf("two models: %+v %v", two, err)
	}
	for _, raw := range []string{`{}`, `{"models": null}`, `{"models": [{"name": "m"}]}`} {
		if got, err := deployment.ServingOf(deployment.DefinitionLayer{Raw: json.RawMessage(raw)}); err != nil || len(got.Ports) != 0 {
			t.Errorf("%s: %+v %v, want no port", raw, got, err)
		}
	}
	for _, raw := range []string{
		`[1]`, `{"models": [{"service": 1}]}`, `{"models": [{"service": {"port": "x"}}]}`, `{"models": [{"service": {"port": 70000}}]}`,
		`{"models": [{"service": {"port": 80, "health_check": {"enable": true, "interval": -1}}}]}`,
	} {
		if _, err := deployment.ServingOf(deployment.DefinitionLayer{Raw: json.RawMessage(raw)}); err == nil {
			t.Errorf("%s: no error", raw)
		}
	}
}

// A runtime variant that reads the model folder and no stored definition leaves the ports to
// the file.
func TestLayersOfAFileDefinition(t *testing.T) {
	r := deployment.PortlessRevision{ReadsFiles: true, Default: json.RawMessage(variantDefault)}
	if _, ok := r.Layers(); ok {
		t.Error("the default stands in for the file")
	}
	r.Stored = json.RawMessage(variantDefault)
	if _, ok := r.Layers(); !ok {
		t.Error("the stored definition holds the file")
	}
}
