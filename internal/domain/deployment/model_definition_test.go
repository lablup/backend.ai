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
		"the default is not under a stored definition": {
			`{"models": [{"service": {"port": 8100, "health_check": null}}]}`, "", serving(8100, nil),
		},
		"a check that does not meet the rules is left out": {
			"", `{"models": [{"service": {"health_check": {"interval": -1}}}]}`, serving(8000, nil),
		},
		"a check that cannot be read is left out": {
			"", `{"models": [{"service": {"health_check": {"interval": "often"}}}]}`, serving(8000, nil),
		},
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

// The request is over the preset model by model and key by key, and a null does not count.
func TestMergeModelDefinitions(t *testing.T) {
	const preset = `{"models": [{"name": "m", "service": {"port": 8000, "shell": "/bin/sh", "health-check": {"enable": true, "path": "/h"}}, "metadata": {"title": "t"}}, {"name": "n"}]}`
	for name, tt := range map[string]struct{ request, want string }{
		"a port alone": {
			`{"models": [{"service": {"port": 9000, "health_check": {"path": null}}, "name": null}]}`,
			`{"models": [{"name": "m", "service": {"port": 9000, "shell": "/bin/sh", "health_check": {"enable": true, "path": "/h"}}, "metadata": {"title": "t"}}, {"name": "n"}]}`,
		},
		"a null shell and metadata value": {
			`{"models": [{"service": {"shell": null}, "metadata": {"title": null}}]}`,
			`{"models": [{"name": "m", "service": {"port": 8000, "shell": null, "health_check": {"enable": true, "path": "/h"}}, "metadata": {"title": null}}, {"name": "n"}]}`,
		},
		"no model": {`{"models": []}`, `{"models": [{"name": "m", "service": {"port": 8000, "shell": "/bin/sh", "health-check": {"enable": true, "path": "/h"}}, "metadata": {"title": "t"}}, {"name": "n"}]}`},
	} {
		got, err := deployment.MergeModelDefinitions([]byte(preset), []byte(tt.request))
		if err != nil || !sameJSON(t, got, []byte(tt.want)) {
			t.Errorf("%s: %s %v, want %s", name, got, err, tt.want)
		}
	}
	if got, err := deployment.MergeModelDefinitions(nil, []byte("null")); got != nil || err != nil {
		t.Errorf("none = %s %v", got, err)
	}
	if _, err := deployment.MergeModelDefinitions([]byte(`[1]`)); err == nil {
		t.Error("a list is taken")
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

// A named definition path is cleaned, unless it has `..`.
func TestDefinitionCandidates(t *testing.T) {
	for in, want := range map[string]string{
		"./model-definition.yaml": "model-definition.yaml", "conf//m.yaml": "conf/m.yaml",
		"a/../m.yaml": "a/../m.yaml", "../m.yaml": "../m.yaml", "/etc//m.yaml": "/etc/m.yaml",
	} {
		if got := (deployment.ModelFolder{DefinitionPath: in}).Candidates(); len(got) != 1 || got[0] != want {
			t.Errorf("%q: %v, want %q", in, got, want)
		}
	}
}
