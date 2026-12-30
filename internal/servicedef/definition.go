package servicedef

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
)

// ErrInvalidDefinition is a service definition, or an argument list, that cannot be read.
var ErrInvalidDefinition = errors.New("invalid service definition")

// DefaultDir is the directory of the service definitions in an image.
const DefaultDir = "/etc/backend.ai/service-defs"

// Definition is the service definition of one app.
type Definition struct {
	Name             string
	Command          CommandLine
	Shell            *string // nil or empty: a string command is split instead of run by a shell
	Noop             bool
	URLTemplate      string
	Actions          []ActionDefinition
	Env              map[string]string
	AllowedEnvs      []string
	AllowedArguments []string
	DefaultArguments Arguments
}

// CommandLine is the command of a service definition: a script or an argument list.
type CommandLine struct {
	Script string
	Args   []string // nil for a script
}

// UnmarshalJSON reads a string or a list of strings.
func (c *CommandLine) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte("[")) {
		return json.Unmarshal(data, &c.Args)
	}
	return json.Unmarshal(data, &c.Script)
}

// Argument is an option name and the values that follow it.
type Argument struct {
	Name   string
	Values []string
}

// Arguments is a JSON object of option names, in the order of the document.
// A value is a string, a list of strings or null (the name alone). null for the object is no argument.
type Arguments []Argument

// UnmarshalJSON reads the object. A repeated name keeps its first position and its last value.
func (a *Arguments) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil // as main, which takes null for no argument
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return fmt.Errorf("%w: arguments are not an object", ErrInvalidDefinition)
	}
	positions := map[string]int{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%w: malformed arguments", ErrInvalidDefinition)
		}
		name, _ := key.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return fmt.Errorf("%w: malformed arguments", ErrInvalidDefinition)
		}
		argument := Argument{Name: name}
		if bytes.HasPrefix(raw, []byte(`"`)) {
			argument.Values = []string{""}
			err = json.Unmarshal(raw, &argument.Values[0])
		} else {
			err = json.Unmarshal(raw, &argument.Values)
		}
		if err != nil {
			return fmt.Errorf("%w: argument %q is not a string, a list of strings or null", ErrInvalidDefinition, name)
		}
		if at, ok := positions[name]; ok {
			(*a)[at] = argument
			continue
		}
		positions[name] = len(*a)
		*a = append(*a, argument)
	}
	return nil
}

// Load reads every *.json file of dir, keyed by the file name without the extension.
// A missing directory holds no definition. No file outside dir is read, through a link either.
func Load(dir string) (map[string]Definition, error) {
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return map[string]Definition{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open the service definition directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	files, err := fs.Glob(root.FS(), "*.json")
	if err != nil {
		return nil, fmt.Errorf("list the service definitions: %w", err)
	}
	definitions := make(map[string]Definition, len(files))
	for _, file := range files {
		definition, err := read(root, file)
		if err != nil {
			return nil, fmt.Errorf("service definition %q: %w", file, err)
		}
		definitions[definition.Name] = definition
	}
	return definitions, nil
}

func read(root *os.Root, file string) (Definition, error) {
	info, err := root.Stat(file)
	if err != nil {
		return Definition{}, err
	}
	// Opening a pipe would block.
	if !info.Mode().IsRegular() {
		return Definition{}, fmt.Errorf("%w: not a regular file", ErrInvalidDefinition)
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return Definition{}, err
	}
	return parse(strings.TrimSuffix(file, ".json"), data)
}

// parse reads the keys one by one: a struct would match them regardless of case. A JSON error is
// not wrapped, for it quotes the input.
func parse(name string, data []byte) (Definition, error) {
	var members map[string]json.RawMessage
	if json.Unmarshal(data, &members) != nil {
		return Definition{}, fmt.Errorf("%w: not a JSON object", ErrInvalidDefinition)
	}
	shell := "bash"
	definition := Definition{Name: name, Shell: &shell}
	var command *CommandLine
	var prestart, prestartActions []ActionDefinition
	for _, key := range slices.Sorted(maps.Keys(members)) {
		var err error
		switch raw := members[key]; key {
		case "command":
			err = json.Unmarshal(raw, &command)
		case "shell":
			err = json.Unmarshal(raw, &definition.Shell)
		case "noop":
			err = json.Unmarshal(raw, &definition.Noop)
		case "url_template":
			err = json.Unmarshal(raw, &definition.URLTemplate)
		case "prestart":
			err = json.Unmarshal(raw, &prestart)
		case "prestart_actions":
			err = json.Unmarshal(raw, &prestartActions)
		case "env":
			err = json.Unmarshal(raw, &definition.Env)
		case "allowed_envs":
			err = json.Unmarshal(raw, &definition.AllowedEnvs)
		case "allowed_arguments":
			err = json.Unmarshal(raw, &definition.AllowedArguments)
		case "default_arguments":
			err = json.Unmarshal(raw, &definition.DefaultArguments)
		default:
			return Definition{}, fmt.Errorf("%w: unknown key %q", ErrInvalidDefinition, key)
		}
		if err != nil {
			return Definition{}, fmt.Errorf("%w: key %q has a value of the wrong type", ErrInvalidDefinition, key)
		}
	}
	if command == nil {
		return Definition{}, fmt.Errorf("%w: no command", ErrInvalidDefinition)
	}
	definition.Command = *command
	definition.Actions = prestartActions
	if prestart != nil {
		definition.Actions = prestart
	}
	return definition, nil
}
