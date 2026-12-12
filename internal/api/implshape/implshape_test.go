package implshape_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/api/implshape"
	"github.com/lablup/backend.ai/internal/domain/implementation"
)

type secretStruct struct {
	Username string `json:"username"`
}

func TestSchemaShapeOfAPlugin(t *testing.T) {
	t.Parallel()
	schema := json.RawMessage(`{"type":"object","required":["endpoint"],"additionalProperties":false,
		"properties":{"endpoint":{"type":"string","format":"uri"},"timeout":{"type":"integer","minimum":1}}}`)
	s, err := implshape.NewSchema(schema)
	if err != nil {
		t.Fatal(err)
	}
	if props := s.Properties(); len(props) != 2 || props[0].Name != "endpoint" || props[1].Type != "integer" {
		t.Fatalf("properties %+v", props)
	}
	if err := s.Validate(json.RawMessage(`{"endpoint":"https://x","timeout":5}`)); err != nil {
		t.Fatal(err)
	}
	err = s.Validate(json.RawMessage(`{"endpoint":"https://x","timeout":0}`))
	fe, ok := err.(implementation.FieldErrors)
	if !ok || fe[0].Path != "timeout" {
		t.Fatalf("minimum: %v", err)
	}
	if err := s.Validate(json.RawMessage(`{"timeout":5}`)); err == nil {
		t.Fatal("a missing required field is accepted")
	}
	for name, bad := range map[string]string{
		"not an object schema": `{"type":"string"}`,
		"remote reference":     `{"type":"object","additionalProperties":false,"properties":{"a":{"$ref":"https://example.invalid/s.json"}}}`,
		"not JSON":             `{`,
		"invalid keyword":      `{"type":"object","additionalProperties":false,"properties":{"a":{"type":"nope"}}}`,
	} {
		if _, err := implshape.NewSchema(json.RawMessage(bad)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestStructShapeRejectsUnsupportedTypes(t *testing.T) {
	t.Parallel()
	type withChan struct {
		C chan int `json:"c"`
	}
	type embedded struct{ secretStruct }
	if _, err := implshape.NewStruct[withChan](nil); err == nil {
		t.Error("a channel field")
	}
	if _, err := implshape.NewStruct[embedded](nil); err == nil {
		t.Error("an embedded field")
	}
	if _, err := implshape.NewStruct[int](nil); err == nil {
		t.Error("a non-struct")
	}
}
