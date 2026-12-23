package deployment_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The file is over the default of the variant and the preset, and under the request.
func TestModelFileGoesBetweenThePresetAndTheRequest(t *testing.T) {
	variant := `{"models":[{"name":"m","service":{"port":1,"start_command":"variant"}}]}`
	preset := `{"models":[{"service":{"port":2,"start_command":"preset","health_check":{"enable":true,"path":"/preset"}}}]}`
	file := deployment.ModelFile{Asked: true, Definition: json.RawMessage(`{"models":[{"service":{"port":3,"start_command":"file"}}]}`)}
	request := `{"models":[{"service":{"port":4}}]}`

	layers := file.Between(definitions(preset, request), true)
	got := serve(t, deployment.ModelSources{Definitions: append(definitions(variant), layers...)})
	want := []deployment.Port{{Port: 4, Protocol: deployment.PortPreopen}}
	if !slices.Equal(got.Ports, want) || got.Startup == nil || *got.Startup != inFolder("file") || got.HealthCheck == nil || got.HealthCheck.Path == nil || *got.HealthCheck.Path != "/preset" {
		t.Errorf("serving = %v %v %+v", got.Ports, got.Startup, got.HealthCheck)
	}
	got = serve(t, deployment.ModelSources{Definitions: file.Between(definitions(preset), false)})
	if got.Ports[0].Port != 3 {
		t.Errorf("ports = %v, the file is over the preset", got.Ports)
	}
}

func TestServeModelRefusesAQuotedPathInsideAnotherQuote(t *testing.T) {
	src := func(path, command string) deployment.ModelSources {
		raw, err := json.Marshal(map[string]any{"models": []any{map[string]any{"model_path": path, "service": map[string]any{"port": 1, "start_command": command}}}})
		if err != nil {
			t.Fatal(err)
		}
		return deployment.ModelSources{Definitions: definitions(string(raw))}
	}
	for _, command := range []string{`sh -c 'serve "{model_path}"'`, `sh -c "serve '{model_path}'"`} {
		_, err := deployment.ServeModel(errcode.Create, src("/a b", command))
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want invalid input", command, err)
		}
		serve(t, src("/plain", command))
	}
	for _, command := range []string{`serve "{model_path}"`, `echo "it's" '{model_path}'`, "# don't\nserve '{model_path}'"} {
		got := serve(t, src("/a b", command))
		if got.Startup == nil || !strings.Contains(*got.Startup, `'/a b'`) {
			t.Errorf("%s: command = %v", command, got.Startup)
		}
	}
}

func TestServeModelAppendsAfterAContinuationWithBlankSpace(t *testing.T) {
	for _, command := range []string{"serve \\\n", "serve \\\n  ", "serve \\ ", "serve ;\\\n "} {
		raw, err := json.Marshal(map[string]any{"models": []any{map[string]any{"service": map[string]any{"port": 1, "start_command": command}}}})
		if err != nil {
			t.Fatal(err)
		}
		got := serve(t, deployment.ModelSources{Definitions: definitions(string(raw)), VariantName: "vllm"})
		if got.Startup == nil || strings.Contains(*got.Startup, `\`) || !strings.Contains(*got.Startup, "--served-model-name ") {
			t.Errorf("%q: command = %q", command, *got.Startup)
		}
	}
}

func TestServeModelLeavesTheModelNameToThePresetArguments(t *testing.T) {
	for _, c := range []struct{ variant, flag string }{
		{"vllm", "--served-model-name"}, {"mlxcel", "-a"}, {"sglang", "--served-model-name=x"},
	} {
		got := serve(t, deployment.ModelSources{
			Definitions: definitions(`{"models":[{"service":{"port":1,"start_command":"serve"}}]}`),
			VariantName: c.variant, Values: []deployment.PresetValue{presetValue("args", "str", c.flag, "mine")},
		})
		if want := inFolder("serve " + c.flag + " mine"); got.Startup == nil || *got.Startup != want {
			t.Errorf("%s: command = %v, want %q", c.variant, got.Startup, want)
		}
	}
}
