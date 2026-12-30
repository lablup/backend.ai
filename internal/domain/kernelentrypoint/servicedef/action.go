package servicedef

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

// ActionKind is the name of a prepare action.
type ActionKind string

// The prepare actions of main (service_actions.py).
const (
	WriteFile     ActionKind = "write_file"
	WriteTempfile ActionKind = "write_tempfile"
	MakeDirectory ActionKind = "mkdir"
	RunCommand    ActionKind = "run_command"
	Log           ActionKind = "log"
)

// ActionDefinition is a prepare action as the service definition writes it.
type ActionDefinition struct {
	Action ActionKind
	Args   map[string]json.RawMessage
	Ref    string // the variable that takes the result
}

// UnmarshalJSON reads action, args and ref, matching the case of the keys.
func (d *ActionDefinition) UnmarshalJSON(data []byte) error {
	var members map[string]json.RawMessage
	err := json.Unmarshal(data, &members)
	if raw, ok := members["action"]; ok && err == nil {
		err = json.Unmarshal(raw, &d.Action)
	}
	if raw, ok := members["args"]; ok && err == nil {
		err = json.Unmarshal(raw, &d.Args)
	}
	if raw, ok := members["ref"]; ok && err == nil {
		err = json.Unmarshal(raw, &d.Ref)
	}
	if err != nil {
		return fmt.Errorf("%w: malformed action", ErrInvalidDefinition)
	}
	return nil
}

// Action is a prepare action with its variables filled. Each kind sets its own fields.
type Action struct {
	Kind     ActionKind
	Filename string   // write_file
	Body     []string // write_file, write_tempfile
	Mode     string   // write_file, write_tempfile: octal file mode
	Append   bool     // write_file
	Path     string   // mkdir
	Command  []string // run_command
	Echo     bool     // run_command
	Message  string   // log
	Debug    bool     // log
}

// params returns the required and the optional argument names; false for an unknown action.
func (k ActionKind) params() ([]string, []string) {
	switch k {
	case WriteFile:
		return []string{"filename", "body"}, []string{"mode", "append"}
	case WriteTempfile:
		return []string{"body"}, []string{"mode"}
	case MakeDirectory:
		return []string{"path"}, nil
	case RunCommand:
		return []string{"command"}, []string{"echo"}
	case Log:
		return []string{"message"}, []string{"debug"}
	}
	return nil, nil
}

// render fills the variables of the arguments. A string is formatted as a whole, so a literal
// brace is written twice, unlike in a command.
func (d ActionDefinition) render(vars variables) (Action, error) {
	required, optional := d.Action.params()
	if required == nil {
		return Action{}, fmt.Errorf("%w: unknown action %q", ErrInvalidDefinition, d.Action)
	}
	for _, name := range required {
		if _, ok := d.Args[name]; !ok {
			return Action{}, fmt.Errorf("%w: action %q has no argument %q", ErrInvalidDefinition, d.Action, name)
		}
	}
	action := Action{Kind: d.Action, Mode: "644"}
	for name, raw := range d.Args {
		if !slices.Contains(required, name) && !slices.Contains(optional, name) {
			return Action{}, fmt.Errorf("%w: action %q does not take argument %q", ErrInvalidDefinition, d.Action, name)
		}
		var err error
		switch name {
		case "filename":
			action.Filename, err = vars.formatString(raw)
		case "body":
			// write_tempfile of main writes a string as it is: the same file as a list of one line.
			if d.Action == WriteTempfile && bytes.HasPrefix(raw, []byte(`"`)) {
				var line string
				line, err = vars.formatString(raw)
				action.Body = []string{line}
			} else {
				action.Body, err = vars.formatList(raw)
			}
		case "mode":
			action.Mode, err = vars.formatString(raw)
		case "path":
			action.Path, err = vars.formatString(raw)
		case "command":
			action.Command, err = vars.formatCommand(raw)
		case "message":
			action.Message, err = vars.formatString(raw)
		case "append":
			action.Append, err = flag(raw)
		case "echo":
			action.Echo, err = flag(raw)
		case "debug":
			action.Debug, err = flag(raw)
		}
		if err != nil {
			return Action{}, fmt.Errorf("action %q argument %q: %w", d.Action, name, err)
		}
	}
	return action, nil
}

func flag(raw json.RawMessage) (bool, error) {
	var set bool
	if json.Unmarshal(raw, &set) != nil {
		return false, fmt.Errorf("%w: not a boolean", ErrInvalidDefinition)
	}
	return set, nil
}

func (v variables) formatString(raw json.RawMessage) (string, error) {
	text, err := stringOf(raw)
	if err != nil {
		return "", err
	}
	return v.format(text)
}

func (v variables) formatList(raw json.RawMessage) ([]string, error) {
	list, err := stringsOf(raw)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return nil, fmt.Errorf("%w: not a list of strings", ErrInvalidDefinition)
	}
	for i, text := range list {
		formatted, err := v.format(text)
		if err != nil {
			return nil, err
		}
		list[i] = formatted
	}
	return list, nil
}

// formatCommand also takes a number, in its JSON spelling.
func (v variables) formatCommand(raw json.RawMessage) ([]string, error) {
	var members []json.RawMessage
	if json.Unmarshal(raw, &members) != nil || members == nil {
		return nil, fmt.Errorf("%w: not a list of strings and numbers", ErrInvalidDefinition)
	}
	command := make([]string, len(members))
	for i, member := range members {
		if bytes.IndexByte([]byte("-0123456789"), member[0]) >= 0 {
			command[i] = string(member)
			continue
		}
		text, err := v.formatString(member)
		if err != nil {
			return nil, err
		}
		command[i] = text
	}
	return command, nil
}
