package app

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
)

// envSessionID is the variable with the id of the session, which the name of the login cookie of
// Jupyter holds.
const envSessionID = "BACKENDAI_SESSION_ID"

// noSessionID stands for a session id that is not one.
const noSessionID = "00000000-0000-0000-0000-000000000000"

// imageApps are the built-in apps and the apps of the service definitions of the image. A
// built-in app comes first, as in the apps a session keeps.
type imageApps struct {
	builtin builtinApps
	dir     string             // the directory of the service definitions
	base    servicedef.Request // what every start of this kernel has
}

func newImageApps(cfg kernelentrypoint.Config, builtin builtinApps) imageApps {
	base := servicedef.Request{RuntimePath: cfg.RuntimePath, SessionID: sessionID(os.Getenv(envSessionID))}
	return imageApps{builtin: builtin, dir: definitionDir, base: base}
}

// sessionID is the text of a session id in lower case, and noSessionID for what is none.
func sessionID(text string) string {
	form := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	if id := strings.ToLower(text); form.MatchString(id) {
		return id
	}
	slog.Warn("the kernel has no session id", "variable", envSessionID)
	return noSessionID
}

// command reads the definitions at each start. An app without one, or with one that has nothing
// to start, is unsupported.
func (s imageApps) command(spec appSpec, run servicedef.Runner) (command, error) {
	if spec.name == ttydName {
		return s.builtin.command(spec, run)
	}
	definitions, err := loadDefinitions(s.dir)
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
	var env []string
	for _, name := range slices.Sorted(maps.Keys(launch.Env)) {
		env = append(env, name+"="+launch.Env[name])
	}
	path, err := lookPath(launch.Command[0], mergeEnviron(os.Environ(), env), s.builtin.home)
	if err != nil {
		slog.Warn("the command of the app is not found", "app", spec.name)
		return command{}, ErrUnsupported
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

// defaultPath is searched by a command without PATH, as by Python.
const defaultPath = "/bin:/usr/bin"

// lookPath finds a name without a slash in the PATH of env, the environment the command gets, as
// main does. A relative directory of it is read from dir, the directory of the command, and so is
// a name that is a relative path, which the start resolves.
func lookPath(name string, env []string, dir string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	list := defaultPath
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "PATH="); ok {
			list = value
		}
	}
	for _, directory := range filepath.SplitList(list) {
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(dir, directory)
		}
		// With a slash it is checked as it is: a file this user may execute.
		if path, err := exec.LookPath(filepath.Join(directory, name)); err == nil {
			return path, nil
		}
	}
	return "", syscall.ENOENT
}
