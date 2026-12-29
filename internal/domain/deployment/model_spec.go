package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// What the deployment revision of a model deployment takes from its model revision (BEP-1104).

// defaultShell is the shell a model definition names when it names none. A command of this shell
// is not wrapped.
const defaultShell = "/bin/bash"

// modelPathPlaceholder is replaced with the mount destination of the model folder, as the
// manager replaces it.
const modelPathPlaceholder = "{model_path}"

// The targets and the value types of a runtime variant preset the start command and the
// environment take.
const (
	presetTargetArgs = "args"
	presetTargetEnv  = "env"
	presetTypeFlag   = "flag"
)

// ModelSources are the sources of the deployment revision of a model revision.
type ModelSources struct {
	// ServedName is the name a model server answers as: the id of the deployment.
	ServedName string
	// DeploymentName is the value of BACKEND_MODEL_NAME when the environment names none.
	DeploymentName string
	VariantName    string
	// NoFile is why a runtime variant that reads the definition of the model folder got none
	// (ModelFile.Absence); empty otherwise.
	NoFile string
	// Definitions are the model definitions from the lowest priority to the highest: the
	// default of the runtime variant, the one of the revision preset, the file of the model
	// folder and the one of the request.
	Definitions []json.RawMessage
	// Metrics is the metrics endpoint of the runtime variant; nil for none.
	Metrics *MetricsEndpoint
	// Startup and Bootstrap are the start command and the bootstrap script of the revision
	// preset or of the request. The command of the definition replaces Startup, and the script
	// of the pre-start actions follows Bootstrap.
	Startup, Bootstrap *string
	// StartupRequested reports that Startup is the one of the request. A definition with a
	// command of its own then is invalid input, so the command of the request is not dropped.
	StartupRequested bool
	// Values are the values of the runtime variant presets.
	Values []PresetValue
	// Environ is the environment of the revision preset and the request.
	Environ json.RawMessage
	// Destination is where the request mounts the model folder; nil for none.
	Destination *string
	// Migrated reports a revision main made: a health check with max_retries 0, which main took
	// as one failure, is read as 1.
	Migrated bool
}

// ModelServing is what the deployment revision of a model revision takes.
type ModelServing struct {
	Ports       []Port
	HealthCheck *HealthCheckInput
	Metrics     *MetricsEndpoint
	// Startup and Bootstrap are nil for none.
	Startup, Bootstrap *string
	Environ            json.RawMessage
	// Destination is where the model folder is mounted.
	Destination string
}

// modelNameVariable and modelPathVariable tell a model server the name of its deployment and
// the path of the model folder.
const (
	modelNameVariable = "BACKEND_MODEL_NAME"
	modelPathVariable = "BACKEND_MODEL_PATH"
)

// templateOpening opens a template expression of a model definition, which is not supported.
const templateOpening = "${{"

// servedModel is the first model of a merged model definition. definition is the merged one.
type servedModel struct {
	definition []byte
	path       *string
	service    map[string]json.RawMessage
}

// ServeModel merges the definitions of the sources and returns what the deployment revision
// takes from them. The ports are the service ports of every model, as ServingOf reads them,
// with the port of the metrics endpoint; the other values are those of the first model. A
// first model with no port or a definition that breaks a rule is invalid input, and the
// message names the field.
func ServeModel(op errcode.Operation, src ModelSources) (ModelServing, error) {
	var zero ModelServing
	model, err := firstModel(op, src.Definitions, nil)
	if err != nil {
		return zero, err
	}
	out := ModelServing{Destination: DefaultModelMountDestination, Metrics: src.Metrics}
	if d := src.Destination; d != nil && *d != "" {
		if err := checkModelPath(op, "modelMountConfig.mountDestination", *d); err != nil {
			return zero, err
		}
		out.Destination = *d
	}
	if p := model.path; p != nil {
		if err := checkModelPath(op, "models[0].model_path", *p); err != nil {
			return zero, err
		}
		out.Destination = *p
	}
	// The path is known now, so a command written as a list takes it before it is quoted.
	if model, err = firstModel(op, src.Definitions, &out.Destination); err != nil {
		return zero, err
	}
	port, err := model.port(op, src.NoFile)
	if err != nil {
		return zero, err
	}
	if out.Ports, err = model.ports(op, src.Metrics); err != nil {
		return zero, err
	}
	if out.HealthCheck, err = model.healthCheck(op, port, src.Migrated); err != nil {
		return zero, err
	}
	preset, err := presetArguments(src, out.Destination)
	if err != nil {
		return zero, invalid(op, "environ is a JSON object")
	}
	// The runtime variant presets put their own names on the environment.
	// A revision main made keeps the names it has; its replicas leave out those no kernel takes.
	if !src.Migrated {
		if err := CheckEnvironNames(op, preset.environ); err != nil {
			return zero, err
		}
	}
	out.Environ = preset.environ
	if out.Startup, err = model.command(op, src, commandParts{args: preset.args, destination: out.Destination}); err != nil {
		return zero, err
	}
	if out.Bootstrap, err = model.bootstrap(op, src.Bootstrap, out.Destination); err != nil {
		return zero, err
	}
	return out, nil
}

// checkModelPath checks a path the model folder is mounted at.
func checkModelPath(op errcode.Operation, field, path string) error {
	if !strings.HasPrefix(path, "/") || utf8.RuneCountInString(path) > MaxMountPathLength {
		return invalid(op, fmt.Sprintf("%s is an absolute path of at most %d characters", field, MaxMountPathLength))
	}
	return nil
}

// StoredDefinition merges the definitions of a model revision, from the lowest priority to the
// highest, as ServeModel merges them, and keeps each command in the form it was written, so
// ServeModel gives the same result from it. It returns nil for none.
func StoredDefinition(layers ...json.RawMessage) (json.RawMessage, error) {
	normalized := make([][]byte, 0, len(layers))
	for _, d := range layers {
		layer, err := startCommandKey(d, nil)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, layer)
	}
	return MergeModelDefinitions(normalized...)
}

// firstModel merges the definitions and reads the first model; a definition with no model is an
// empty one. destination is as in startCommandKey.
func firstModel(op errcode.Operation, definitions []json.RawMessage, destination *string) (servedModel, error) {
	layers := make([][]byte, 0, len(definitions))
	for _, d := range definitions {
		layer, err := startCommandKey(d, destination)
		if err != nil {
			return servedModel{}, invalid(op, "modelDefinition is an object whose models are a list of objects")
		}
		layers = append(layers, layer)
	}
	merged, err := MergeModelDefinitions(layers...)
	if err != nil {
		return servedModel{}, invalid(op, "modelDefinition is a JSON object")
	}
	var tree struct {
		Models []map[string]json.RawMessage `json:"models"`
	}
	if merged != nil {
		if err := json.Unmarshal(merged, &tree); err != nil {
			return servedModel{}, invalid(op, "models is a list of objects")
		}
	}
	out := servedModel{definition: merged}
	if len(tree.Models) == 0 {
		return out, nil
	}
	m := snakeCase(tree.Models[0])
	if raw := m["model_path"]; hasDefinition(raw) {
		if err := json.Unmarshal(raw, &out.path); err != nil {
			return servedModel{}, invalid(op, "models[0].model_path is text")
		}
	}
	if out.service, err = snakeKeys(m["service"]); err != nil {
		return servedModel{}, invalid(op, "models[0].service is an object")
	}
	return out, nil
}

// startCommandKey writes the start command of each model of a definition as `start_command`, so
// the layers merge it whatever key each names it with. `command` wins over `start_command`.
// With destination, a list of arguments takes it as the model path and is quoted into one line;
// without, the command stays as written.
func startCommandKey(definition json.RawMessage, destination *string) ([]byte, error) {
	tree, err := snakeKeys(definition)
	if err != nil || tree == nil || !hasDefinition(tree["models"]) {
		return definition, err
	}
	var models []map[string]json.RawMessage
	if err := json.Unmarshal(tree["models"], &models); err != nil {
		return nil, err
	}
	for i, m := range models {
		if m == nil {
			continue
		}
		model := snakeCase(m)
		models[i] = model
		service, err := snakeKeys(model["service"])
		if err != nil {
			return nil, err
		}
		if service == nil {
			continue
		}
		if raw := service["command"]; hasDefinition(raw) {
			service["start_command"] = raw
		}
		delete(service, "command")
		var args []string
		if raw := service["start_command"]; destination != nil && hasDefinition(raw) && json.Unmarshal(raw, &args) == nil {
			for j := range args {
				args[j] = strings.ReplaceAll(args[j], modelPathPlaceholder, *destination)
			}
			if service["start_command"], err = json.Marshal(shellJoin(args)); err != nil {
				return nil, err
			}
		}
		if model["service"], err = json.Marshal(service); err != nil {
			return nil, err
		}
	}
	if tree["models"], err = json.Marshal(models); err != nil {
		return nil, err
	}
	return json.Marshal(tree)
}

func (m servedModel) port(op errcode.Operation, noFile string) (int32, error) {
	msg := fmt.Sprintf("models[0].service.port is needed, a number from 1 to %d", maxPortNumber)
	if noFile != "" {
		msg += "; " + noFile
	}
	var port *int32
	if raw := m.service["port"]; hasDefinition(raw) {
		if err := json.Unmarshal(raw, &port); err != nil {
			port = nil
		}
	}
	if port == nil || *port < 1 || *port > maxPortNumber {
		return 0, invalid(op, msg)
	}
	return *port, nil
}

// ports are the service ports of the models with the port of the metrics endpoint.
func (m servedModel) ports(op errcode.Operation, metrics *MetricsEndpoint) ([]Port, error) {
	serving, err := ServingOf(DefinitionLayer{Raw: m.definition})
	if err != nil {
		return nil, invalid(op, "models[].service.port: "+err.Error())
	}
	out := serving.Ports
	if metrics != nil && !slices.ContainsFunc(out, func(p Port) bool { return p.Port == metrics.Port }) {
		out = append(out, Port{Port: metrics.Port, Protocol: PortPreopen})
	}
	if len(out) > MaxPorts {
		return nil, invalid(op, fmt.Sprintf("models[].service.port and the metrics port are at most %d ports", MaxPorts))
	}
	return out, nil
}

// healthCheck is the health check of the model when it is enabled.
func (m servedModel) healthCheck(op errcode.Operation, port int32, migrated bool) (*HealthCheckInput, error) {
	h, ok := parseHealthCheck(m.service["health_check"], false)
	if !ok {
		return nil, invalid(op, "models[0].service.health_check has a value of the wrong type")
	}
	if h.Enable == nil || !*h.Enable {
		return nil, nil
	}
	if migrated {
		h.MaxRetries = oneForNoRetries(h.MaxRetries)
	}
	check := HealthCheckInput{
		Port: port, Path: h.Path, Interval: h.Interval, MaxRetries: h.MaxRetries,
		InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: h.ExpectedStatusCode,
	}
	if err := check.check(op); err != nil {
		return nil, err
	}
	return &check, nil
}

// appliedPresets is what the values of the runtime variant presets give: the environment and
// the arguments of the start command.
type appliedPresets struct {
	environ json.RawMessage
	args    []string
}

// presetArguments puts the environment values of the runtime variant presets on the
// environment, with the name of the deployment as BACKEND_MODEL_NAME and the path of the model
// folder as BACKEND_MODEL_PATH when nothing names them, and returns the arguments of the
// others, in the order of the preset ids.
func presetArguments(src ModelSources, destination string) (appliedPresets, error) {
	environ, values := src.Environ, src.Values
	env := map[string]json.RawMessage{}
	if hasDefinition(environ) {
		if err := json.Unmarshal(environ, &env); err != nil {
			return appliedPresets{}, err
		}
	}
	sorted := slices.Clone(values)
	slices.SortFunc(sorted, func(a, b PresetValue) int { return strings.Compare(presetIDText(a), presetIDText(b)) })
	var args []string
	for _, v := range sorted {
		switch v.PresetTarget {
		case presetTargetEnv:
			b, err := json.Marshal(v.Value)
			if err != nil {
				return appliedPresets{}, err
			}
			env[v.Key] = b
		case presetTargetArgs:
			if v.ValueType != presetTypeFlag {
				args = append(args, v.Key, v.Value)
			} else if on := strings.ToLower(v.Value); on == "true" || on == "1" {
				args = append(args, v.Key)
			}
		}
	}
	for name, value := range map[string]string{modelNameVariable: src.DeploymentName, modelPathVariable: destination} {
		if _, named := env[name]; named {
			continue
		}
		b, err := json.Marshal(value)
		if err != nil {
			return appliedPresets{}, err
		}
		env[name] = b
	}
	out, err := json.Marshal(env)
	return appliedPresets{environ: out, args: args}, err
}

func presetIDText(v PresetValue) string {
	if v.RuntimeVariantPresetID == nil {
		return ""
	}
	return v.RuntimeVariantPresetID.String()
}

// commandParts is what goes around the command of a definition.
type commandParts struct {
	args        []string
	destination string
}

// command is the start command: the one of the definition, else the one of the revision preset,
// with the served model name and the arguments of the presets, wrapped in the shell of the
// definition when it is not the default one, and run in the model folder. As in the manager, an
// argument appended to a command that ends with a comment, `&` or a here-document does not reach
// the command.
func (m servedModel) command(op errcode.Operation, src ModelSources, parts commandParts) (*string, error) {
	var command string
	if raw := m.service["start_command"]; hasDefinition(raw) {
		if err := json.Unmarshal(raw, &command); err != nil {
			return nil, invalid(op, "models[0].service.start_command is text or a list of text")
		}
	}
	field := "models[0].service.start_command"
	if command != "" && src.StartupRequested {
		return nil, invalid(op, "startupCommand is not used with a model definition that has a start command: set "+field+" in modelDefinition")
	}
	if command != "" {
		var ok bool
		if command, ok = withModelPath(command, parts.destination); !ok {
			return nil, invalid(op, field+" takes a model path with a character a shell reads at '{model_path}' outside other quotes or in a command written as a list")
		}
		command = withoutContinuation(command)
		if !namesModel(src.VariantName, parts.args) {
			command = servedNameAppended(command, src.VariantName, src.ServedName)
		}
	} else if src.Startup != nil {
		field, command = "the startup command of the revision preset", withoutContinuation(*src.Startup)
		if src.StartupRequested {
			field = "startupCommand"
		}
	}
	if strings.Contains(command, templateOpening) {
		return nil, invalid(op, field+": "+templateOpening+" }} is not supported")
	}
	shell := defaultShell
	if raw, ok := m.service["shell"]; ok {
		var named *string
		if err := json.Unmarshal(raw, &named); err != nil {
			return nil, invalid(op, "models[0].service.shell is text or null")
		}
		shell = ""
		if named != nil {
			shell = *named
		}
	}
	if command == "" {
		if len(parts.args) > 0 {
			return nil, invalid(op, "a preset value of the args target needs a start command: models[0].service.start_command")
		}
		return nil, nil
	}
	if len(parts.args) > 0 {
		command = appendable(command) + " " + shellJoin(parts.args)
	}
	enter := "cd " + shellQuote(parts.destination) + " && "
	if shell != "" && shell != defaultShell {
		command = enter + shellQuote(shell) + " -c " + shellQuote(command)
	} else {
		// The group keeps a command of several lines or with `;` or `||` behind the cd.
		command = enter + "{\n" + command + "\n}"
	}
	if strings.ContainsRune(command, 0) {
		return nil, invalid(op, "the start command has a NUL character")
	}
	return &command, nil
}

// withModelPath puts path into a command written as text. A quoted placeholder is replaced with
// its quotes by the quoted path. ok is false for a placeholder elsewhere and a path a shell would
// not read as one word, which a quoted placeholder inside another quote is too.
func withModelPath(command, path string) (out string, ok bool) {
	quoted := shellQuote(path)
	if quoted != path && quotedPlaceholderInQuote(command) {
		return command, false
	}
	out = strings.ReplaceAll(command, "'"+modelPathPlaceholder+"'", quoted)
	out = strings.ReplaceAll(out, `"`+modelPathPlaceholder+`"`, quoted)
	if strings.Contains(out, modelPathPlaceholder) && quoted != path {
		return command, false
	}
	return strings.ReplaceAll(out, modelPathPlaceholder, path), true
}

// quotedPlaceholderInQuote reports a placeholder with its quotes that a shell reads inside
// another quote, as in `sh -c 'serve "{model_path}"'`.
func quotedPlaceholderInQuote(command string) bool {
	var open byte
	for i := 0; i < len(command); i++ {
		c := command[i]
		isQuote := c == '\'' || c == '"'
		if isQuote && strings.HasPrefix(command[i+1:], modelPathPlaceholder+string(c)) {
			if open != 0 {
				return true
			}
			i += len(modelPathPlaceholder) + 1
			continue
		}
		switch {
		case open == '\'':
			if c == open {
				open = 0
			}
		case c == '\\':
			i++
		case open == '"':
			if c == open {
				open = 0
			}
		case isQuote:
			open = c
		case c == '#' && (i == 0 || strings.IndexByte(" \t\r\n;&|(", command[i-1]) >= 0):
			// A quote in a comment opens nothing.
			if end := strings.IndexByte(command[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(command)
			}
		}
	}
	return false
}

// blank is the space a shell command ends with.
const blank = " \t\r\n"

// withoutContinuation is command without a `\` at its end that would continue the line into what
// follows, blank space after it or not.
func withoutContinuation(command string) string {
	for {
		line := strings.TrimRight(command, blank)
		if (len(line)-len(strings.TrimRight(line, `\`)))%2 == 0 {
			return command
		}
		command = line[:len(line)-1]
	}
}

// modelNameFlags are the flags that name the served model, for the runtime variants whose server
// takes one.
func modelNameFlags(variant string) []string {
	return map[string][]string{
		"vllm":   {"--served-model-name"},
		"sglang": {"--served-model-name"},
		"mlxcel": {"--alias", "-a"},
	}[variant]
}

// namesModel reports arguments that hold a flag of the served model name.
func namesModel(variant string, args []string) bool {
	flags := modelNameFlags(variant)
	return slices.ContainsFunc(args, func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return slices.Contains(flags, name)
	})
}

// servedNameAppended appends the argument that names the served model, for a runtime variant
// whose server takes one and a command that has none, as `_with_served_model_name` of the
// manager does. The default name of these servers is the path the model is mounted at.
func servedNameAppended(command, variant, name string) string {
	flags := modelNameFlags(variant)
	if len(flags) == 0 {
		return command
	}
	quoted := make([]string, len(flags))
	for i, f := range flags {
		quoted[i] = regexp.QuoteMeta(f)
	}
	if regexp.MustCompile(`(?:^|\s)(?:` + strings.Join(quoted, "|") + `)(?:=|\s|$)`).MatchString(command) {
		return command
	}
	return appendable(command) + " " + flags[0] + " " + shellQuote(name)
}

// appendable is command without what would end it before an appended argument: trailing blank
// space, a `\` that continues the line and a `;` that terminates it.
func appendable(command string) string {
	out := strings.TrimRight(withoutContinuation(command), blank)
	if strings.HasSuffix(out, ";") && !strings.HasSuffix(out, `\;`) && !strings.HasSuffix(out, ";;") {
		out = strings.TrimRight(withoutContinuation(strings.TrimSuffix(out, ";")), blank)
	}
	return out
}

// preStartAction is one pre-start action of a model definition.
type preStartAction struct {
	Action string                     `json:"action"`
	Args   map[string]json.RawMessage `json:"args"`
	Ref    *string                    `json:"ref"`
}

// bootstrap is the bootstrap script of the revision preset followed by the pre-start actions of
// the model as shell commands. The preset script runs in a subshell, so its `exit` or `set -e`
// does not stop the actions; its failure is not an error, as for every bootstrap script.
func (m servedModel) bootstrap(op errcode.Operation, preset *string, destination string) (*string, error) {
	var actions []preStartAction
	if raw := m.service["pre_start_actions"]; hasDefinition(raw) {
		if err := json.Unmarshal(raw, &actions); err != nil {
			return nil, invalid(op, "models[0].service.pre_start_actions is a list of actions with args")
		}
	}
	var lines []string
	if preset != nil && *preset != "" {
		script := *preset
		if len(actions) > 0 {
			script = "(\n" + script + "\n)"
		}
		lines = append(lines, script)
	}
	for i, a := range actions {
		line, err := a.shell(destination)
		if err != nil {
			return nil, invalid(op, fmt.Sprintf("models[0].service.pre_start_actions[%d]: %v", i, err))
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil, nil
	}
	script := strings.Join(lines, "\n")
	if utf8.RuneCountInString(script) > MaxBootstrapLength {
		return nil, invalid(op, fmt.Sprintf("the bootstrap script of pre_start_actions is at most %d characters", MaxBootstrapLength))
	}
	return &script, nil
}

// actionArgs reads the arguments of one action. The first error stays.
type actionArgs struct {
	args        map[string]json.RawMessage
	destination string
	used        map[string]bool
	err         error
}

func (a *actionArgs) read(name string, required bool, v json.Unmarshaler) {
	a.used[name] = true
	raw, ok := a.args[name]
	if !ok || !hasDefinition(raw) {
		if required && a.err == nil {
			a.err = fmt.Errorf("args.%s is needed", name)
		}
		return
	}
	if err := v.UnmarshalJSON(raw); err != nil && a.err == nil {
		a.err = fmt.Errorf("args.%s has the wrong type", name)
	}
}

// argText is a text argument with the model path placeholder replaced.
type argText struct {
	value       string
	destination string
}

func (t *argText) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	t.value = strings.ReplaceAll(s, modelPathPlaceholder, t.destination)
	return nil
}

type argTexts struct {
	values      []string
	destination string
}

func (t *argTexts) UnmarshalJSON(raw []byte) error {
	var s []string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	for _, v := range s {
		t.values = append(t.values, strings.ReplaceAll(v, modelPathPlaceholder, t.destination))
	}
	return nil
}

type argBool bool

func (b *argBool) UnmarshalJSON(raw []byte) error { return json.Unmarshal(raw, (*bool)(b)) }

func (a *actionArgs) text(name string, required bool) string {
	t := argText{destination: a.destination}
	a.read(name, required, &t)
	return t.value
}

// shell is the action as shell commands. Every value is quoted.
func (p preStartAction) shell(destination string) (string, error) {
	if p.Ref != nil {
		return "", fmt.Errorf("ref is not supported")
	}
	for name, raw := range p.Args {
		if bytes.Contains(raw, []byte(templateOpening)) {
			return "", fmt.Errorf("args.%s: %s }} is not supported", name, templateOpening)
		}
	}
	a := &actionArgs{args: p.Args, destination: destination, used: map[string]bool{}}
	var line string
	switch p.Action {
	case "write_file":
		line = a.writeFile()
	case "mkdir":
		line = "mkdir -p -- " + shellQuote(a.text("path", true))
	case "run_command":
		command := argTexts{destination: destination}
		var echo argBool
		a.read("command", true, &command)
		a.read("echo", false, &echo)
		if a.err == nil && len(command.values) == 0 {
			a.err = fmt.Errorf("args.command is needed")
		}
		line = shellJoin(command.values)
		if !bool(echo) {
			line += " >/dev/null 2>&1"
		}
	case "log":
		var debug argBool
		a.read("debug", false, &debug)
		line = "printf '%s\\n' " + shellQuote(a.text("message", true))
	default:
		return "", fmt.Errorf("action %q is not supported", p.Action)
	}
	for name := range p.Args {
		if !a.used[name] {
			return "", fmt.Errorf("args.%s is not an argument of %s", name, p.Action)
		}
	}
	if a.err != nil {
		return "", a.err
	}
	if strings.ContainsRune(line, 0) {
		return "", fmt.Errorf("a value has a NUL character")
	}
	return line, nil
}

// writeFile writes each line of the body and a newline, then sets the mode.
func (a *actionArgs) writeFile() string {
	name := shellQuote(a.text("filename", true))
	body := argTexts{destination: a.destination}
	var appends argBool
	a.read("body", true, &body)
	a.read("append", false, &appends)
	mode := a.text("mode", false)
	if mode == "" {
		mode = "644"
	}
	if n, err := strconv.ParseUint(mode, 8, 32); (err != nil || n > 0o7777) && a.err == nil {
		a.err = fmt.Errorf("args.mode is an octal file mode")
	}
	redirect := ">"
	if appends {
		redirect = ">>"
	}
	line := ": " + redirect + " " + name
	if len(body.values) > 0 {
		quoted := make([]string, len(body.values))
		for i, l := range body.values {
			quoted[i] = shellQuote(l)
		}
		line = "printf '%s\\n' " + strings.Join(quoted, " ") + " " + redirect + " " + name
	}
	return line + " && chmod -- " + shellQuote(mode) + " " + name
}

// shellQuote quotes s as one word of a POSIX shell, as `shlex.quote` of Python does. The module
// has no library for it.
func shellQuote(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%_+=:,./-", r)
	}
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !plain(r) }) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// shellJoin quotes each word and joins them with spaces.
func shellJoin(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = shellQuote(w)
	}
	return strings.Join(out, " ")
}
