package servicedef

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// The refusals of a start request.
var (
	ErrArgumentNotAllowed = errors.New("argument not allowed for the service")
	ErrEnvNotAllowed      = errors.New("environment variable not allowed for the service")
	ErrEnvExists          = errors.New("environment variable already set and not overwritable")
)

// Runner runs a prepare action. The result is used when the action has a ref: write_tempfile
// returns the path as Text, run_command the out and err Fields, and the others the Text "None".
type Runner interface {
	Run(ctx context.Context, action Action) (Value, error)
}

// Request is one start of an app.
type Request struct {
	RuntimePath  string // the ai.backend.runtime-path label of the image
	Ports        []int
	Arguments    Arguments
	Envs         map[string]string
	ExistingEnvs []string // the environment variables of the kernel
	SessionID    entity.SessionID
}

// Launch is the process of an app. Env is added to the environment of the kernel.
type Launch struct {
	Noop    bool // nothing to start
	Command []string
	Env     map[string]string
}

// Resolve checks the request, runs the prepare actions in order and builds the command. A refused
// request runs no action.
func (d Definition) Resolve(ctx context.Context, req Request, runner Runner) (Launch, error) {
	if d.Noop {
		return Launch{Noop: true}, nil
	}
	arguments, err := d.arguments(req.Arguments)
	if err != nil {
		return Launch{}, err
	}
	if err := d.checkEnvs(req); err != nil {
		return Launch{}, err
	}
	vars := variables{"ports": {List: make([]string, len(req.Ports))}}
	for i, port := range req.Ports {
		vars["ports"].List[i] = strconv.Itoa(port)
	}
	if req.RuntimePath != "" {
		vars["runtime_path"] = Value{Text: req.RuntimePath}
	}
	for _, definition := range d.Actions {
		action, err := definition.render(vars)
		if err != nil {
			return Launch{}, err
		}
		result, err := runner.Run(ctx, action)
		if err != nil {
			return Launch{}, fmt.Errorf("run action %q: %w", action.Kind, err)
		}
		if definition.Ref != "" {
			vars[definition.Ref] = result
		}
	}
	command, err := d.command(vars)
	if err != nil {
		return Launch{}, err
	}
	for _, argument := range arguments {
		parts := append([]string{argument.Name}, argument.Values...)
		// A requested argument goes in as given: a template would read the variables and an error
		// would quote the request.
		requested := slices.ContainsFunc(req.Arguments, func(a Argument) bool { return a.Name == argument.Name })
		for _, part := range parts {
			if !requested {
				if part, err = vars.apply(part); err != nil {
					return Launch{}, fmt.Errorf("argument %q: %w", argument.Name, err)
				}
			}
			command = append(command, part)
		}
	}
	env, err := d.env(req.Envs, vars)
	if err != nil {
		return Launch{}, err
	}
	// Jupyter's default login cookie lasts 30 days under a name that carries the host port.
	if d.Name == "jupyter" || d.Name == "jupyterlab" {
		command = append(command,
			`--IdentityProvider.cookie_options={"expires_days": None}`,
			"--IdentityProvider.cookie_name=bai-jupyter-"+req.SessionID.String())
	}
	return Launch{Command: command, Env: env}, nil
}

// arguments puts the requested arguments over the default ones.
func (d Definition) arguments(requested Arguments) (Arguments, error) {
	merged := slices.Clone(d.DefaultArguments)
	for _, argument := range requested {
		if !slices.Contains(d.AllowedArguments, argument.Name) {
			return nil, fmt.Errorf("%w: %s", ErrArgumentNotAllowed, argument.Name)
		}
		at := slices.IndexFunc(merged, func(a Argument) bool { return a.Name == argument.Name })
		if at < 0 {
			merged = append(merged, argument)
		} else {
			merged[at] = argument
		}
	}
	return merged, nil
}

func (d Definition) checkEnvs(req Request) error {
	for _, name := range slices.Sorted(maps.Keys(req.Envs)) {
		if !slices.Contains(d.AllowedEnvs, name) {
			return fmt.Errorf("%w: %s", ErrEnvNotAllowed, name)
		}
		if slices.Contains(req.ExistingEnvs, name) {
			return fmt.Errorf("%w: %s", ErrEnvExists, name)
		}
	}
	return nil
}

// command splits a script before filling it, so a value with spaces stays one argument.
func (d Definition) command(vars variables) ([]string, error) {
	parts := slices.Clone(d.Command.Args)
	switch {
	case parts != nil:
	case d.Shell != nil && *d.Shell != "":
		parts = []string{*d.Shell, "-c", d.Command.Script}
	default:
		words, err := split(d.Command.Script)
		if err != nil {
			return nil, err
		}
		parts = words
	}
	for i, part := range parts {
		text, err := vars.apply(part)
		if err != nil {
			return nil, fmt.Errorf("command: %w", err)
		}
		parts[i] = text
	}
	return parts, nil
}

// env fills the variables of the definition over the requested ones, which are kept as given.
func (d Definition) env(requested map[string]string, vars variables) (map[string]string, error) {
	env := map[string]string{}
	maps.Copy(env, requested)
	for _, name := range slices.Sorted(maps.Keys(d.Env)) {
		key, err := vars.apply(name)
		if err != nil {
			return nil, fmt.Errorf("environment variable %q: %w", name, err)
		}
		value, err := vars.apply(d.Env[name])
		if err != nil {
			return nil, fmt.Errorf("environment variable %q: %w", name, err)
		}
		env[key] = value
	}
	return env, nil
}
