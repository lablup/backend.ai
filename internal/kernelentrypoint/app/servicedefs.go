package app

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/servicedef"
)

// envSessionID is the variable with the id of the session, which the name of the login cookie of
// Jupyter holds.
const envSessionID = "BACKENDAI_SESSION_ID"

// imageApps are the built-in apps and the apps of the service definitions of the image. A
// built-in app comes first, as in the apps a session keeps.
type imageApps struct {
	builtin builtinApps
	dir     string             // the directory of the service definitions
	base    servicedef.Request // what every start of this kernel has
}

func newImageApps(cfg kernelentrypoint.Config, builtin builtinApps) imageApps {
	base := servicedef.Request{RuntimePath: cfg.RuntimePath}
	if err := base.SessionID.UnmarshalText([]byte(os.Getenv(envSessionID))); err != nil {
		slog.Warn("the kernel has no session id", "variable", envSessionID)
	}
	return imageApps{builtin: builtin, dir: servicedef.DefaultDir, base: base}
}

// command reads the definitions at each start. An app without one, or with one that has nothing
// to start, is unsupported.
func (s imageApps) command(spec appSpec, run servicedef.Runner) (command, error) {
	if spec.name == ttydName {
		return s.builtin.command(spec, run)
	}
	definitions, err := servicedef.Load(s.dir)
	if err != nil {
		return command{}, err
	}
	definition, ok := definitions[spec.name]
	if !ok {
		return command{}, ErrUnsupported
	}
	launch, err := definition.Resolve(context.Background(), s.request(spec), run)
	if err != nil {
		return command{}, err
	}
	if launch.Noop || len(launch.Command) == 0 {
		return command{}, ErrUnsupported
	}
	path, err := lookPath(launch.Command[0])
	if err != nil {
		slog.Warn("the command of the app is not found", "app", spec.name)
		return command{}, ErrUnsupported
	}
	var env []string
	for _, name := range slices.Sorted(maps.Keys(launch.Env)) {
		env = append(env, name+"="+launch.Env[name])
	}
	return command{path: path, argv: launch.Command, env: env, dir: s.builtin.home}, nil
}

func (s imageApps) request(spec appSpec) servicedef.Request {
	req := s.base
	req.Ports = spec.ports
	req.Envs = spec.req.Environ
	for _, a := range spec.req.Arguments {
		req.Arguments = append(req.Arguments, servicedef.Argument(a))
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		req.ExistingEnvs = append(req.ExistingEnvs, name)
	}
	return req
}

// lookPath finds a name without a slash in PATH. A path is left to the start, which reads a
// relative one from the directory of the command.
func lookPath(name string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", syscall.ENOENT
	}
	return path, nil
}
