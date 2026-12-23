package deployment_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const servedName = "0196f000-0000-7000-8000-000000000001"

func definitions(layers ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(layers))
	for i, l := range layers {
		out[i] = json.RawMessage(l)
	}
	return out
}

func serve(t *testing.T, src deployment.ModelSources) deployment.ModelServing {
	t.Helper()
	src.ServedName = servedName
	got, err := deployment.ServeModel(errcode.Create, src)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func presetValue(target, typ, key, value string) deployment.PresetValue {
	id := entity.NewID[entity.RuntimeVariantPresetKind](servedUUID(key))
	return deployment.PresetValue{RuntimeVariantPresetID: &id, PresetTarget: target, ValueType: typ, Key: key, Value: value}
}

func TestServeModelMergesTheDefinitionsInOrder(t *testing.T) {
	got := serve(t, deployment.ModelSources{
		Definitions: definitions(
			`{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"base serve {model_path}","health_check":{"enable":true,"path":"/health","max_retries":3}}}]}`,
			`{"models":[{"service":{"port":8001,"command":["preset","serve","a b","{model_path}"]}}]}`,
			`{"models":[{"model-path":"/data","service":{"health-check":{"path":"/ready"}}}]}`,
		),
		Metrics: &deployment.MetricsEndpoint{Port: 9100, Path: "/metrics"},
	})
	want := []deployment.Port{{Port: 8001, Protocol: deployment.PortPreopen}, {Port: 9100, Protocol: deployment.PortPreopen}}
	if !slices.Equal(got.Ports, want) {
		t.Errorf("ports = %v, want %v", got.Ports, want)
	}
	if h := got.HealthCheck; h == nil || h.Port != 8001 || *h.Path != "/ready" || *h.MaxRetries != 3 {
		t.Errorf("health check = %+v", h)
	}
	if got.Destination != "/data" {
		t.Errorf("destination = %q", got.Destination)
	}
	if got.Startup == nil || *got.Startup != "cd /data && {\npreset serve 'a b' /data\n}" {
		t.Errorf("startup = %q", *got.Startup)
	}
	if got.Metrics == nil || got.Metrics.Port != 9100 || got.Bootstrap != nil {
		t.Errorf("metrics = %v, bootstrap = %v", got.Metrics, got.Bootstrap)
	}
}

func TestServeModelAppliesThePresetValues(t *testing.T) {
	got := serve(t, deployment.ModelSources{
		DeploymentName: "web",
		Definitions:    definitions(`{"models":[{"service":{"port":8000,"start_command":"serve"}}]}`),
		Environ:        json.RawMessage(`{"A":"1","B":"2"}`),
		Values: []deployment.PresetValue{
			presetValue("env", "str", "B", "3"),
			presetValue("args", "str", "--name", "it's $HOME"),
			presetValue("args", "flag", "--on", "TRUE"),
			presetValue("args", "flag", "--off", "false"),
		},
	})
	var environ map[string]string
	if err := json.Unmarshal(got.Environ, &environ); err != nil || environ["A"] != "1" || environ["B"] != "3" || environ["BACKEND_MODEL_NAME"] != "web" {
		t.Errorf("environ = %s, %v", got.Environ, err)
	}
	for _, part := range []string{"serve ", `--name 'it'"'"'s $HOME'`, "--on"} {
		if !strings.Contains(*got.Startup, part) {
			t.Errorf("startup = %q, want it to hold %q", *got.Startup, part)
		}
	}
	if strings.Contains(*got.Startup, "--off") {
		t.Errorf("startup = %q holds a flag that is off", *got.Startup)
	}
}

func TestServeModelAppendsTheServedModelName(t *testing.T) {
	cases := []struct {
		variant, command, want string
	}{
		{"vllm", "vllm serve /models", "vllm serve /models --served-model-name " + servedName},
		{"sglang", "python -m sglang\n", "python -m sglang --served-model-name " + servedName},
		{"mlxcel", "mlxcel-server", "mlxcel-server --alias " + servedName},
		{"mlxcel", "mlxcel-server -a mine", "mlxcel-server -a mine"},
		{"vllm", "vllm serve --served-model-name=mine", "vllm serve --served-model-name=mine"},
		{"custom", "serve", "serve"},
	}
	for _, c := range cases {
		definition, err := json.Marshal(map[string][]map[string]map[string]string{"models": {{"service": {"start_command": c.command}}}})
		if err != nil {
			t.Fatal(err)
		}
		got := serve(t, deployment.ModelSources{VariantName: c.variant, Definitions: definitions(string(definition), `{"models":[{"service":{"port":8000}}]}`)})
		if *got.Startup != inFolder(c.want) {
			t.Errorf("%s %q: startup = %q, want %q", c.variant, c.command, *got.Startup, c.want)
		}
	}
}

func TestServeModelWrapsTheCommandInItsShell(t *testing.T) {
	cases := []struct {
		shell, want string
	}{
		{`"/bin/bash"`, inFolder("echo 'a'")},
		{`null`, inFolder("echo 'a'")},
		{`""`, inFolder("echo 'a'")},
		{`"/bin/sh"`, `cd /models && /bin/sh -c 'echo '"'"'a'"'"''`},
	}
	for _, c := range cases {
		got := serve(t, deployment.ModelSources{Definitions: definitions(`{"models":[{"service":{"port":8000,"start_command":"echo 'a'","shell":` + c.shell + `}}]}`)})
		if *got.Startup != c.want {
			t.Errorf("shell %s: startup = %q, want %q", c.shell, *got.Startup, c.want)
		}
	}
}

func TestServeModelUsesThePresetCommandWithoutADefinedOne(t *testing.T) {
	preset, script := "preset-command", "echo preset"
	got := serve(t, deployment.ModelSources{Startup: &preset, Bootstrap: &script, Definitions: definitions(`{"models":[{"service":{"port":8000,"pre_start_actions":[{"action":"log","args":{"message":"hi"}}]}}]}`)})
	if *got.Startup != inFolder(preset) || *got.Bootstrap != "(\necho preset\n)\nprintf '%s\\n' hi" {
		t.Errorf("startup = %q, bootstrap = %q", *got.Startup, *got.Bootstrap)
	}
}

// The values of the actions reach the shell as they are: the script is run.
func TestServeModelQuotesEveryValueOfThePreStartActions(t *testing.T) {
	dir := t.TempDir()
	hostile := "a 'quoted' \"double\" $HOME `id` $(id)\nsecond line; rm x"
	actions := []map[string]any{
		{"action": "mkdir", "args": map[string]any{"path": filepath.Join(dir, "sub dir")}},
		{"action": "write_file", "args": map[string]any{"filename": filepath.Join(dir, "sub dir", "f'$x"), "body": []string{hostile, "tail"}, "mode": "600"}},
		{"action": "write_file", "args": map[string]any{"filename": filepath.Join(dir, "sub dir", "f'$x"), "body": []string{"more"}, "append": true}},
		{"action": "write_file", "args": map[string]any{"filename": filepath.Join(dir, "empty"), "body": []string{}}},
		{"action": "run_command", "args": map[string]any{"command": []string{"touch", filepath.Join(dir, hostile[:12])}}},
		{"action": "log", "args": map[string]any{"message": hostile, "debug": true}},
	}
	definition, err := json.Marshal(map[string]any{"models": []any{map[string]any{"service": map[string]any{"port": 8000, "pre_start_actions": actions}}}})
	if err != nil {
		t.Fatal(err)
	}
	got := serve(t, deployment.ModelSources{Definitions: definitions(string(definition))})
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-ec", *got.Bootstrap).Output()
	if err != nil {
		t.Fatalf("run %q: %v", *got.Bootstrap, err)
	}
	if string(out) != hostile+"\n" {
		t.Errorf("log printed %q", out)
	}
	file, err := os.ReadFile(filepath.Join(dir, "sub dir", "f'$x"))
	if err != nil || string(file) != hostile+"\ntail\nmore\n" {
		t.Errorf("file = %q, %v", file, err)
	}
	for _, name := range []string{"empty", hostile[:12]} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestServeModelRefusesABadDefinition(t *testing.T) {
	service := func(s string) string { return `{"models":[{"service":` + s + `}]}` }
	cases := []struct {
		name  string
		src   deployment.ModelSources
		field string
	}{
		{"no definition", deployment.ModelSources{Definitions: definitions(`{}`)}, "service.port"},
		{"no port", deployment.ModelSources{Definitions: definitions(service(`{"start_command":"x"}`))}, "service.port"},
		{"no port and no file", deployment.ModelSources{NoFile: deployment.ModelFile{}.Absence()}, "model-definition.yaml or model-definition.yml"},
		{"no port and an unreadable folder", deployment.ModelSources{NoFile: deployment.ModelFile{Unreadable: "the model folder is unmanaged"}.Absence()},
			"the model folder is unmanaged"},
		{"port out of range", deployment.ModelSources{Definitions: definitions(service(`{"port":70000}`))}, "service.port"},
		{"port text", deployment.ModelSources{Definitions: definitions(service(`{"port":"x"}`))}, "service.port"},
		{"relative model path", deployment.ModelSources{Definitions: definitions(`{"models":[{"model_path":"data","service":{"port":1}}]}`)}, "model_path"},
		{"health check type", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"health_check":{"enable":"yes"}}`))}, "health_check"},
		{"health check rule", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"health_check":{"enable":true,"interval":0}}`))}, "interval"},
		{"command type", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"start_command":1}`))}, "start_command"},
		{"args with no command", deployment.ModelSources{Definitions: definitions(service(`{"port":1}`)), Values: []deployment.PresetValue{presetValue("args", "str", "--a", "1")}}, "start command"},
		{"ref", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"mkdir","args":{"path":"/a"},"ref":"x"}]}`))}, "ref"},
		{"write_tempfile", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"write_tempfile","args":{}}]}`))}, "write_tempfile"},
		{"unknown action", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"explode"}]}`))}, "explode"},
		{"unknown argument", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"mkdir","args":{"path":"/a","mode":"1"}}]}`))}, "args.mode"},
		{"missing argument", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"write_file","args":{"body":[]}}]}`))}, "args.filename"},
		{"bad mode", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"write_file","args":{"filename":"f","body":[],"mode":"u+x"}}]}`))}, "args.mode"},
		{"template in the command", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"start_command":["serve","${{ secrets.A }}"]}`))}, "start_command"},
		{"template in an action", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"log","args":{"message":"${{ a }}"}}]}`))}, "args.message"},
		{"relative mount destination", deployment.ModelSources{Destination: new("data")}, "mountDestination"},
		{"path a shell reads in a text command", deployment.ModelSources{Definitions: definitions(`{"models":[{"model_path":"/a'b","service":{"port":1,"start_command":"serve {model_path}"}}]}`)}, "start_command"},
		{"NUL", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"log","args":{"message":"\u0000"}}]}`))}, "NUL"},
		{"long script", deployment.ModelSources{Definitions: definitions(service(`{"port":1,"pre_start_actions":[{"action":"log","args":{"message":"` + strings.Repeat("a", deployment.MaxBootstrapLength) + `"}}]}`))}, "characters"},
	}
	for _, c := range cases {
		_, err := deployment.ServeModel(errcode.Create, c.src)
		var e *errcode.Error
		if !errors.As(err, &e) || e.Kind != errcode.InvalidInput || !strings.Contains(e.Error()+e.Msg, c.field) {
			t.Errorf("%s: err = %v, want invalid input that names %q", c.name, err, c.field)
		}
	}
}

// servedUUID is a stable id of a preset value: the ids order the arguments.
func servedUUID(key string) uuid.UUID { return uuid.NewSHA1(uuid.Nil, []byte(key)) }

func TestServeModelTakesThePortsOfEveryModel(t *testing.T) {
	got := serve(t, deployment.ModelSources{
		Definitions: definitions(`{"models":[{"service":{"port":8000,"health_check":{"enable":true}}},{"service":{"port":8001,"start_command":"other"}},{"service":{"port":8000}}]}`),
		Environ:     json.RawMessage(`{"BACKEND_MODEL_NAME":"mine"}`),
	})
	want := []deployment.Port{{Port: 8000, Protocol: deployment.PortPreopen}, {Port: 8001, Protocol: deployment.PortPreopen}}
	if !slices.Equal(got.Ports, want) || got.HealthCheck == nil || got.HealthCheck.Port != 8000 || got.Startup != nil {
		t.Errorf("serving = %v %+v %v", got.Ports, got.HealthCheck, got.Startup)
	}
	if string(got.Environ) != `{"BACKEND_MODEL_NAME":"mine","BACKEND_MODEL_PATH":"/models"}` {
		t.Errorf("environ = %s", got.Environ)
	}
}

// inFolder is a start command of the default shell, run in the model folder.
func inFolder(command string) string { return "cd /models && {\n" + command + "\n}" }

// The commands and the scripts are run, so their meaning is that of the shell.
func TestServeModelCommandsRunInTheModelFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a 'b' $c")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, command, want string
	}{
		{"list", `["echo","{model_path}"]`, dir + " --x y\n"},
		{"ends with a semicolon", `"echo a;\n"`, "a --x y\n"},
		{"several lines", `"echo first\necho second"`, "first\nsecond --x y\n"},
		{"or", `"false || echo b"`, "b --x y\n"},
	}
	for _, c := range cases {
		definition, err := json.Marshal(map[string]any{"models": []any{map[string]any{"model_path": dir}}})
		if err != nil {
			t.Fatal(err)
		}
		got := serve(t, deployment.ModelSources{
			Definitions: definitions(string(definition), `{"models":[{"service":{"port":8000,"command":`+c.command+`}}]}`),
			Values:      []deployment.PresetValue{presetValue("args", "str", "--x", "y")},
		})
		out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", *got.Startup).Output()
		if err != nil || string(out) != c.want {
			t.Errorf("%s: %q gives %q, %v", c.name, *got.Startup, out, err)
		}
	}
}

func TestServeModelRunsTheActionsAfterThePresetScript(t *testing.T) {
	for _, script := range []string{"exit 0", "set -e\nfalse", "false"} {
		got := serve(t, deployment.ModelSources{Bootstrap: &script, Definitions: definitions(`{"models":[{"service":{"port":8000,"pre_start_actions":[{"action":"log","args":{"message":"after"}}]}}]}`)})
		out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", *got.Bootstrap).Output()
		if err != nil || string(out) != "after\n" {
			t.Errorf("%q: %q, %v", script, out, err)
		}
	}
}

func TestStoredDefinitionGivesTheSameServing(t *testing.T) {
	layers := definitions(`{"models":[{"service":{"port":8000,"command":["a","{model_path}"]}}]}`, `{"models":[{"model_path":"/data","service":{"start_command":"b"}}]}`)
	stored, err := deployment.StoredDefinition(layers...)
	if err != nil {
		t.Fatal(err)
	}
	want := serve(t, deployment.ModelSources{Definitions: layers})
	got := serve(t, deployment.ModelSources{Definitions: []json.RawMessage{stored}})
	if *got.Startup != *want.Startup || got.Destination != want.Destination {
		t.Errorf("startup = %q, want %q", *got.Startup, *want.Startup)
	}
}

func TestServeModelPutsThePathIntoATextCommand(t *testing.T) {
	cases := []struct {
		path, command, want string
	}{
		{"/data/my model", `vllm serve '{model_path}'`, `vllm serve '/data/my model'`},
		{"/models/\ud55c\uae00", `serve "{model_path}"`, "serve '/models/\ud55c\uae00'"},
		{"/models", `serve '{model_path}' {model_path}/a`, `serve /models /models/a`},
		{"/models", "serve \\", "serve "},
		{"/models", "serve \\\n", "serve "},
	}
	for _, c := range cases {
		definition, err := json.Marshal(map[string]any{"models": []any{map[string]any{"model_path": c.path, "service": map[string]any{"port": 8000, "start_command": c.command}}}})
		if err != nil {
			t.Fatal(err)
		}
		got := serve(t, deployment.ModelSources{Definitions: definitions(string(definition))})
		var environ map[string]string
		if err := json.Unmarshal(got.Environ, &environ); err != nil {
			t.Fatal(err)
		}
		quoted := c.path
		if c.path != "/models" {
			quoted = "'" + c.path + "'"
		}
		if want := "cd " + quoted + " && {\n" + c.want + "\n}"; *got.Startup != want || got.Destination != c.path || environ["BACKEND_MODEL_PATH"] != c.path {
			t.Errorf("%q: startup = %q, want %q; destination %q", c.command, *got.Startup, want, got.Destination)
		}
	}
}

func TestServeModelTakesAnEmptyMountDestinationAsTheDefault(t *testing.T) {
	got := serve(t, deployment.ModelSources{Destination: new(""), Definitions: definitions(`{"models":[{"service":{"port":8000,"start_command":"serve"}}]}`)})
	if got.Destination != deployment.DefaultModelMountDestination || *got.Startup != inFolder("serve") || !strings.Contains(string(got.Environ), `"BACKEND_MODEL_PATH":"/models"`) {
		t.Errorf("destination = %q, startup = %q, environ = %s", got.Destination, *got.Startup, got.Environ)
	}
}

func TestServeModelRefusesAStartupCommandOfTheRequestOverTheDefinedOne(t *testing.T) {
	startup := "mine"
	_, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
		Startup: &startup, StartupRequested: true, Definitions: definitions(`{"models":[{"service":{"port":8000,"start_command":"theirs"}}]}`),
	})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "startupCommand") {
		t.Errorf("ServeModel = %v, want InvalidInput that names startupCommand", err)
	}
	got := serve(t, deployment.ModelSources{Startup: &startup, StartupRequested: true, Definitions: definitions(`{"models":[{"service":{"port":8000}}]}`)})
	if *got.Startup != inFolder(startup) {
		t.Errorf("startup = %q", *got.Startup)
	}
}

func TestServeModelNamesTheStartupCommandOfTheRequestInItsError(t *testing.T) {
	startup := "serve ${{ name }}"
	_, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
		Startup: &startup, StartupRequested: true, Definitions: definitions(`{"models":[{"service":{"port":8000}}]}`),
	})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "startupCommand") || strings.Contains(err.Error(), "preset") {
		t.Errorf("ServeModel = %v, want InvalidInput that names startupCommand", err)
	}
}
