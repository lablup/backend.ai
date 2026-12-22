package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// MergeModelDefinitions merges the model definitions a revision is made of, from the lowest
// priority to the highest, as the manager merges them: the models by their position, their
// service, health check and metadata key by key, and a null not counting, except for `shell` and
// for the metadata. It returns nil for none; a definition that is not an object is an error.
func MergeModelDefinitions(layers ...[]byte) ([]byte, error) {
	var out map[string]json.RawMessage
	for _, l := range layers {
		if !hasDefinition(l) {
			continue
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(l, &obj); err != nil {
			return nil, fmt.Errorf("read the model definition: %w", err)
		}
		if out == nil {
			out = obj
			continue
		}
		var err error
		if out, err = mergeKeys(out, obj, definitionLevel); err != nil {
			return nil, err
		}
	}
	if out == nil {
		return nil, nil
	}
	return json.Marshal(out)
}

// definitionPart is a part of a model definition whose keys are merged one by one.
type definitionPart int

const (
	definitionLevel definitionPart = iota
	modelLevel
	serviceLevel
	healthCheckLevel
	metadataLevel
)

// partOf returns the part the value of a key of p is; ok is false for a value replaced whole.
func (p definitionPart) partOf(key string) (part definitionPart, ok bool) {
	switch {
	case p == modelLevel && key == "service":
		return serviceLevel, true
	case p == modelLevel && key == "metadata":
		return metadataLevel, true
	case p == serviceLevel && key == "health_check":
		return healthCheckLevel, true
	}
	return 0, false
}

// takesNull reports a key of p whose null replaces the value below it.
func (p definitionPart) takesNull(key string) bool {
	return p == metadataLevel || (p == serviceLevel && key == "shell")
}

// mergeKeys returns over on base, two objects of the part p. A key in its kebab case form is the
// same as in its snake case form.
func mergeKeys(base, over map[string]json.RawMessage, p definitionPart) (map[string]json.RawMessage, error) {
	out := snakeCase(base)
	for key, v := range snakeCase(over) {
		if !hasDefinition(v) && !p.takesNull(key) {
			continue
		}
		merged, err := mergeValue(out[key], v, p, key)
		if err != nil {
			return nil, err
		}
		out[key] = merged
	}
	return out, nil
}

// mergeValue returns the value over of the key of p on base.
func mergeValue(base, over json.RawMessage, p definitionPart, key string) (json.RawMessage, error) {
	if p == definitionLevel && key == "models" {
		return mergeModels(base, over)
	}
	part, ok := p.partOf(key)
	if !ok {
		return over, nil
	}
	return mergeObject(base, over, part)
}

// mergeObject merges two values of the part p; over replaces base unless both are objects.
func mergeObject(base, over json.RawMessage, p definitionPart) (json.RawMessage, error) {
	var b, o map[string]json.RawMessage
	if json.Unmarshal(base, &b) != nil || json.Unmarshal(over, &o) != nil || b == nil || o == nil {
		return over, nil
	}
	merged, err := mergeKeys(b, o, p)
	if err != nil {
		return nil, err
	}
	return json.Marshal(merged)
}

// mergeModels merges two lists of models by position. An empty list keeps the one below.
func mergeModels(base, over json.RawMessage) (json.RawMessage, error) {
	var b, o []json.RawMessage
	if json.Unmarshal(base, &b) != nil || json.Unmarshal(over, &o) != nil {
		return over, nil
	}
	for i, m := range o {
		if i >= len(b) {
			b = append(b, m)
			continue
		}
		if bytes.Equal(bytes.TrimSpace(m), []byte("null")) {
			continue
		}
		merged, err := mergeObject(b[i], m, modelLevel)
		if err != nil {
			return nil, err
		}
		b[i] = merged
	}
	return json.Marshal(b)
}

func snakeCase(obj map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(obj))
	for k, v := range obj {
		out[strings.ReplaceAll(k, "-", "_")] = v
	}
	return out
}
