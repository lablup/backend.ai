package servicedef

import (
	"context"
	"os"
	"reflect"
	"testing"
)

type recorder struct {
	actions []Action
	result  Value
}

func (r *recorder) Run(_ context.Context, action Action) (Value, error) {
	r.actions = append(r.actions, action)
	return r.result, nil
}

// The files of testdata are python/service-defs of lablup/backend.ai-kernels. The expected values
// are what main (eaf5ea2b89) returns for them: extract service.py, service_actions.py,
// exception.py, logging.py, base.py and interpolation/ of src/ai/backend/kernel with
// `git show origin/main:<path>` under <dir>/ai/backend/kernel with empty __init__.py files,
// install attrs in a venv and run, with write_tempfile replaced by one that records its
// arguments and returns "/tmp/jupyter_cfg.py":
//
//	parser = ServiceParser({"runtime_path": "/opt/conda/bin/python3"})
//	await parser.parse(Path("testdata"))
//	parser.variables["ports"] = [30000, 30001]
//	cmd, env = await parser.start_service("jupyter", set(), {})
//	BaseRunner._override_jupyter_cookie(runner, "jupyter", cmd) // runner.cmdargs.session_id set
func TestJupyterAsMain(t *testing.T) {
	definitions := map[string]Definition{}
	for _, name := range []string{"jupyter", "jupyterlab"} {
		data, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if definitions[name], err = Parse(name, data); err != nil {
			t.Fatal(err)
		}
	}
	config := []string{
		"c.NotebookApp.allow_root = True\n",
		"c.NotebookApp.ip = \"0.0.0.0\"\n",
		"c.NotebookApp.port = 30000\n",
		"c.NotebookApp.token = \"\"\n",
		"c.IdentityProvider.cookie_options = {'expires_days': None}\n",
		"c.ServerApp.allow_root = True\n",
		"c.ServerApp.ip = \"0.0.0.0\"\n",
		"c.ServerApp.port = 30000\n",
		"c.ServerApp.token = \"\"\n",
		"c.ContentsManager.files_handler_class = None\n",
		"c.FileContentsManager.delete_to_trash = False\n",
		"c.NotebookApp.tornado_settings = {'headers': {'Content-Security-Policy': \"frame-ancestors * 'self' \"}}\n",
		"c.ServerApp.tornado_settings = {'headers': {'Content-Security-Policy': \"frame-ancestors * 'self' \"}}\n",
		"c.JupyterHub.tornado_settings = {'headers': {'Content-Security-Policy': \"frame-ancestors * 'self' \"}}\n",
	}
	for name, module := range map[string]string{"jupyter": "notebook", "jupyterlab": "jupyterlab"} {
		t.Run(name, func(t *testing.T) {
			runner := &recorder{result: Value{Text: "/tmp/jupyter_cfg.py"}}
			got, err := definitions[name].Resolve(t.Context(), Request{
				RuntimePath: "/opt/conda/bin/python3",
				Ports:       []int{30000, 30001},
				SessionID:   "01890000-0000-7000-8000-000000000001",
			}, runner)
			if err != nil {
				t.Fatal(err)
			}
			want := Launch{
				Command: []string{
					"/opt/conda/bin/python3", "-m", module, "--no-browser", "--config", "/tmp/jupyter_cfg.py",
					`--IdentityProvider.cookie_options={"expires_days": None}`,
					"--IdentityProvider.cookie_name=bai-jupyter-01890000-0000-7000-8000-000000000001",
				},
				Env: map[string]string{},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("launch = %+v, want %+v", got, want)
			}
			actions := []Action{{Kind: WriteTempfile, Body: config, Mode: "644"}}
			if !reflect.DeepEqual(runner.actions, actions) {
				t.Errorf("actions = %+v, want %+v", runner.actions, actions)
			}
		})
	}
}
