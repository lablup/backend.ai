package servicedef

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const secret = "s3cr3t"

func load(t *testing.T, document string) (Definition, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.json"), []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	definitions, err := Load(dir)
	return definitions["app"], err
}

func arguments(t *testing.T, document string) Arguments {
	t.Helper()
	var parsed Arguments
	if err := parsed.UnmarshalJSON([]byte(document)); err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestResolve(t *testing.T) {
	const full = `{
		"command": "{runtime_path} -m app --ports {ports}",
		"shell": null,
		"env": {"APP_PORT": "{ports[0]}", "KEEP": "${HOME}"},
		"allowed_envs": ["PASSWORD"],
		"allowed_arguments": ["--auth", "--many", "--bare"],
		"default_arguments": {"--auth": "none", "--port": "${{ ports[1] }}"}
	}`
	tests := []struct {
		name     string
		document string
		request  Request
		args     string
		want     Launch
	}{
		{
			name:     "runtime path, arguments and environment variables",
			document: full,
			request:  Request{RuntimePath: "/usr/local/bin/python", Ports: []int{1, 2}, Envs: map[string]string{"PASSWORD": "{x}"}},
			args:     `{"--many": ["a", "b"], "--auth": "{runtime_path}", "--bare": null}`,
			want: Launch{
				Command: []string{
					"/usr/local/bin/python", "-m", "app", "--ports", "[1, 2]",
					"--auth", "{runtime_path}", "--port", "2", "--many", "a", "b", "--bare",
				},
				Env: map[string]string{"PASSWORD": "{x}", "APP_PORT": "1", "KEEP": "${HOME}"},
			},
		},
		{
			name:     "requested values stay as given",
			document: full,
			request: Request{
				RuntimePath: "/bin/py", Ports: []int{1, 2},
				Envs: map[string]string{"PASSWORD": `{"a": {"runtime_path": "{runtime_path}"}}`},
			},
			args: `{"--auth": "{s3cr3t}", "--many": ["{runtime_path}", "{\"a\": {\"b\": 1}}", "${{ ports[0] }}", "{"]}`,
			want: Launch{
				Command: []string{
					"/bin/py", "-m", "app", "--ports", "[1, 2]",
					"--auth", "{s3cr3t}", "--port", "2",
					"--many", "{runtime_path}", `{"a": {"b": 1}}`, "${{ ports[0] }}", "{",
				},
				Env: map[string]string{
					"PASSWORD": `{"a": {"runtime_path": "{runtime_path}"}}`, "APP_PORT": "1", "KEEP": "${HOME}",
				},
			},
		},
		{
			name:     "shell script and null arguments",
			document: `{"command": "exec {runtime_path} $@"}`,
			request:  Request{RuntimePath: "/bin/py"},
			args:     `null`,
			want:     Launch{Command: []string{"bash", "-c", "exec /bin/py $@"}, Env: map[string]string{}},
		},
		{
			name:     "noop",
			document: `{"command": [], "noop": true}`,
			args:     `{}`,
			want:     Launch{Noop: true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			definition, err := load(t, tc.document)
			if err != nil {
				t.Fatal(err)
			}
			tc.request.Arguments = arguments(t, tc.args)
			got, err := definition.Resolve(t.Context(), tc.request, &recorder{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("launch = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestResolveRefusals(t *testing.T) {
	const document = `{
		"command": ["app"],
		"prestart": [{"action": "mkdir", "args": {"path": "/tmp/a"}}],
		"allowed_envs": ["PASSWORD"],
		"allowed_arguments": ["--auth"]
	}`
	tests := []struct {
		name    string
		request Request
		want    error
		names   string
	}{
		{"argument", Request{Arguments: Arguments{{Name: "--root", Values: []string{secret}}}}, ErrArgumentNotAllowed, "--root"},
		{"environment variable", Request{Envs: map[string]string{"TOKEN": secret}}, ErrEnvNotAllowed, "TOKEN"},
		{
			"overwrite",
			Request{Envs: map[string]string{"PASSWORD": secret}, ExistingEnvs: []string{"PASSWORD"}},
			ErrEnvExists, "PASSWORD",
		},
	}
	definition, err := load(t, document)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := &recorder{}
			_, err := definition.Resolve(t.Context(), tc.request, runner)
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.names) || strings.Contains(err.Error(), secret) {
				t.Errorf("err = %v, want %v naming %s without the value", err, tc.want, tc.names)
			}
			if len(runner.actions) != 0 {
				t.Errorf("a refused request ran %d actions", len(runner.actions))
			}
		})
	}
}

func TestResolveUndefinedVariable(t *testing.T) {
	tests := []struct{ name, document string }{
		{"command", `{"command": ["{missing}"]}`},
		{"runtime path with no value", `{"command": ["{missing}{runtime_path}"]}`},
		{"environment variable", `{"command": ["a"], "env": {"A": "s3cr3t-{missing}"}}`},
		{"default argument", `{"command": ["a"], "default_arguments": {"-a": "${{ missing }}"}}`},
		{"action", `{"command": ["a"], "prestart": [{"action": "log", "args": {"message": "{missing}"}}]}`},
		{"result of an action without ref", `{"command": ["{missing}"], "prestart": [{"action": "mkdir", "args": {"path": "a"}}]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			definition, err := load(t, tc.document)
			if err != nil {
				t.Fatal(err)
			}
			_, err = definition.Resolve(t.Context(), Request{}, &recorder{})
			if !errors.Is(err, ErrUndefinedVariable) || !strings.Contains(err.Error(), "missing") ||
				strings.Contains(err.Error(), secret) {
				t.Errorf("err = %v, want the name of the variable", err)
			}
		})
	}
}

func TestResolveActions(t *testing.T) {
	definition, err := load(t, `{
		"command": ["{run[out]}"],
		"prestart_actions": [
			{"action": "run_command", "args": {"command": ["id", "{ports[0]}"], "echo": true}, "ref": "run"},
			{"action": "write_file", "args": {"filename": "{run[err]}", "body": ["{{}}"], "mode": "600", "append": true}},
			{"action": "log", "args": {"message": "m", "debug": true}}
		]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	runner := &recorder{result: Value{Fields: map[string]string{"out": "o", "err": "e"}}}
	got, err := definition.Resolve(t.Context(), Request{Ports: []int{7}}, runner)
	if err != nil {
		t.Fatal(err)
	}
	want := []Action{
		{Kind: RunCommand, Command: []string{"id", "7"}, Mode: "644", Echo: true},
		{Kind: WriteFile, Filename: "e", Body: []string{"{}"}, Mode: "600", Append: true},
		{Kind: Log, Message: "m", Mode: "644", Debug: true},
	}
	if !reflect.DeepEqual(runner.actions, want) || !slices.Equal(got.Command, []string{"o"}) {
		t.Errorf("actions = %+v, command = %q", runner.actions, got.Command)
	}
}

// The expected pieces are str(piece) of main's run_command, and the body is what write_tempfile
// writes for a string.
func TestResolveActionValuesAsMain(t *testing.T) {
	definition, err := load(t, `{
		"command": ["a"],
		"prestart": [
			{"action": "write_tempfile", "args": {"body": "port = {ports[0]}\n"}},
			{"action": "run_command", "args": {"command": ["sleep", 5, -1, 1.0, 0.5, 12345678901234567890]}}
		]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	runner := &recorder{}
	if _, err := definition.Resolve(t.Context(), Request{Ports: []int{7}}, runner); err != nil {
		t.Fatal(err)
	}
	want := []Action{
		{Kind: WriteTempfile, Body: []string{"port = 7\n"}, Mode: "644"},
		{Kind: RunCommand, Command: []string{"sleep", "5", "-1", "1.0", "0.5", "12345678901234567890"}, Mode: "644"},
	}
	if !reflect.DeepEqual(runner.actions, want) {
		t.Errorf("actions = %+v, want %+v", runner.actions, want)
	}
}

func TestResolveInvalidActions(t *testing.T) {
	for name, action := range map[string]string{
		"unknown action":    `{"action": "rm", "args": {}}`,
		"missing argument":  `{"action": "mkdir", "args": {}}`,
		"unknown argument":  `{"action": "mkdir", "args": {"path": "a", "x": "s3cr3t"}}`,
		"not a string":      `{"action": "mkdir", "args": {"path": 12345}}`,
		"not a list":        `{"action": "run_command", "args": {"command": "s3cr3t"}}`,
		"null in a command": `{"action": "run_command", "args": {"command": ["a", null]}}`,
		"null command":      `{"action": "run_command", "args": {"command": null}}`,
		"null in a body":    `{"action": "write_file", "args": {"filename": "a", "body": [null]}}`,
		"text for a body":   `{"action": "write_file", "args": {"filename": "a", "body": "s3cr3t"}}`,
		"number in a body":  `{"action": "write_tempfile", "args": {"body": [12345]}}`,
		"null path":         `{"action": "mkdir", "args": {"path": null}}`,
		"not a boolean":     `{"action": "log", "args": {"message": "a", "debug": 12345}}`,
	} {
		t.Run(name, func(t *testing.T) {
			definition, err := load(t, `{"command": ["a"], "prestart": [`+action+`]}`)
			if err != nil {
				t.Fatal(err)
			}
			_, err = definition.Resolve(t.Context(), Request{}, &recorder{})
			if !errors.Is(err, ErrInvalidDefinition) || strings.Contains(err.Error(), secret) ||
				strings.Contains(err.Error(), "12345") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestLoadInvalid(t *testing.T) {
	for name, document := range map[string]string{
		"syntax":                   `{"command": ["a"], "env": {"A": s3cr3t}}`,
		"data after the object":    `{"command": "a"} s3cr3t`,
		"not an object":            `"s3cr3t"`,
		"number for a string":      `{"command": "a", "env": {"A": 12345}}`,
		"number for the command":   `{"command": 12345}`,
		"no command":               `{"env": {}}`,
		"unknown key":              `{"command": "a", "extra": "s3cr3t"}`,
		"key in another case":      `{"Command": "a"}`,
		"argument of a wrong type": `{"command": "a", "default_arguments": {"-a": 12345}}`,
		"null in the command":      `{"command": ["a", null]}`,
		"null environment value":   `{"command": "a", "env": {"A": null}}`,
		"null url template":        `{"command": "a", "url_template": null}`,
		"null allowed environment": `{"command": "a", "allowed_envs": [null]}`,
		"null allowed argument":    `{"command": "a", "allowed_arguments": [null]}`,
		"null in a default value":  `{"command": "a", "default_arguments": {"-a": [null]}}`,
		"malformed action":         `{"command": "a", "prestart": [12345]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, document)
			if !errors.Is(err, ErrInvalidDefinition) {
				t.Fatalf("err = %v", err)
			}
			for _, value := range []string{secret, "12345"} {
				if strings.Contains(err.Error(), value) {
					t.Errorf("err has a value: %v", err)
				}
			}
		})
	}
}

func TestLoadStaysInTheDirectory(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte(`{"command": "a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "app.json")); err != nil {
		t.Fatal(err)
	}
	if definitions, err := Load(dir); err == nil {
		t.Errorf("read through a link: %v", definitions)
	}
	missing, err := Load(filepath.Join(dir, "none"))
	if err != nil || len(missing) != 0 {
		t.Errorf("a missing directory: %v, %v", missing, err)
	}
}
