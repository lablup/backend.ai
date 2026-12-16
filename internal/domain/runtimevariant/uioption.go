package runtimevariant

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The ui types of a UI option.
const (
	uiSlider      = "slider"
	uiNumberInput = "number_input"
	uiSelect      = "select"
	uiCheckbox    = "checkbox"
	uiTextInput   = "text_input"
)

// uiRule is what a ui type takes besides `ui_type`: the keys it may hold and the ones it needs.
type uiRule struct{ keys, required []string }

// uiRuleOf returns the rule of a ui type, and false for a value that is not a ui type.
func uiRuleOf(uiType string) (uiRule, bool) {
	switch uiType {
	case uiSlider:
		return uiRule{keys: []string{"slider"}, required: []string{"slider"}}, true
	case uiNumberInput:
		return uiRule{keys: []string{"number"}}, true
	case uiSelect:
		return uiRule{keys: []string{"choices"}, required: []string{"choices"}}, true
	case uiTextInput:
		return uiRule{keys: []string{"text"}}, true
	case uiCheckbox:
		return uiRule{}, true
	}
	return uiRule{}, false
}

// CheckUIOption checks the UI option of a preset: a JSON object with `ui_type` (`slider`,
// `number_input`, `select`, `checkbox` or `text_input`) and the key of that type: `slider`
// (`min`, `max`, `step`, a number each; `min` and `max` are needed), `number` (`min`, `max`),
// `choices` (`items`, a list of `value` and `label`) and `text` (`placeholder`). A key of
// another type, a key that is not listed and a value of another JSON type are invalid.
func CheckUIOption(op errcode.Operation, raw []byte) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return presetInvalid(op, "uiOption must be a JSON object")
	}
	var uiType string
	if v, ok := obj["ui_type"]; !ok || json.Unmarshal(v, &uiType) != nil {
		return presetInvalid(op, "uiOption needs ui_type as a string")
	}
	rule, ok := uiRuleOf(uiType)
	if !ok {
		return presetInvalid(op, fmt.Sprintf("ui_type %q is not slider, number_input, select, checkbox or text_input", uiType))
	}
	for key := range obj {
		if key != "ui_type" && !contains(rule.keys, key) {
			return presetInvalid(op, fmt.Sprintf("uiOption of ui_type %s does not take %q", uiType, key))
		}
	}
	for _, key := range rule.required {
		if _, ok := obj[key]; !ok {
			return presetInvalid(op, fmt.Sprintf("uiOption of ui_type %s needs %q", uiType, key))
		}
	}
	for key, v := range obj {
		if key == "ui_type" || (isNullable(key) && isNull(v)) {
			continue
		}
		if err := checkUISection(op, key, v); err != nil {
			return err
		}
	}
	return nil
}

// isNullable reports whether the section under key may be null: the number and the text settings
// are optional, and a null is as if they were left out.
func isNullable(key string) bool { return key == "number" || key == "text" }

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// checkUISection checks the object under the key of a ui type.
func checkUISection(op errcode.Operation, key string, raw json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return presetInvalid(op, fmt.Sprintf("uiOption %q must be an object", key))
	}
	var fields []uiField
	switch key {
	case "slider":
		fields = []uiField{{"min", numberKind, true}, {"max", numberKind, true}, {"step", numberKind, false}}
	case "number":
		fields = []uiField{{"min", numberKind, false}, {"max", numberKind, false}}
	case "choices":
		fields = []uiField{{"items", itemsKind, true}}
	case "text":
		fields = []uiField{{"placeholder", stringKind, false}}
	}
	for name := range obj {
		if !hasField(fields, name) {
			return presetInvalid(op, fmt.Sprintf("uiOption %q does not take %q", key, name))
		}
	}
	for _, f := range fields {
		v, ok := obj[f.name]
		if !ok || isNull(v) {
			if f.required {
				return presetInvalid(op, fmt.Sprintf("uiOption %q needs %q", key, f.name))
			}
			continue
		}
		if err := f.kind.check(v); err != nil {
			return presetInvalid(op, fmt.Sprintf("uiOption %s.%s: %s", key, f.name, err))
		}
	}
	return nil
}

type uiField struct {
	name     string
	kind     jsonKind
	required bool
}

func hasField(fields []uiField, name string) bool {
	for _, f := range fields {
		if f.name == name {
			return true
		}
	}
	return false
}

type jsonKind int

const (
	numberKind jsonKind = iota
	stringKind
	itemsKind
)

func (k jsonKind) check(raw json.RawMessage) error {
	switch k {
	case numberKind:
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil {
			return fmt.Errorf("must be a number")
		}
	case stringKind:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("must be a string")
		}
	case itemsKind:
		var items []struct {
			Value *string `json:"value"`
			Label *string `json:"label"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&items); err != nil {
			return fmt.Errorf("must be a list of value and label")
		}
		for _, it := range items {
			if it.Value == nil || it.Label == nil {
				return fmt.Errorf("each item needs value and label")
			}
		}
	}
	return nil
}
