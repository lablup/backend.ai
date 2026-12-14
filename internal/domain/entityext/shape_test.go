package entityext_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

type mirror struct {
	Host string `json:"host" description:"Where to connect"`
}

type schemaSample struct {
	Name     string            `json:"name" description:"The display name"`
	Mode     string            `json:"mode,omitempty" enum:"basic,token" default:"basic" description:"How to log in"`
	Retries  int               `json:"retries,omitempty" default:"3"`
	Ratio    float64           `json:"ratio,omitempty"`
	Secure   bool              `json:"secure,omitempty" default:"true"`
	Level    int               `json:"level,omitempty" enum:"1,2,3"`
	Mirror   *mirror           `json:"mirror,omitempty"`
	Tags     []string          `json:"tags,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	Internal string            `json:"-"`
}

func schemaOf(t *testing.T, sh entityext.Shape) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(sh.Schema(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func props(t *testing.T, schema map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("no properties in %v", schema)
	}
	out := map[string]map[string]any{}
	for k, v := range raw {
		out[k], _ = v.(map[string]any)
	}
	return out
}

// The JSON Schema of a struct carries the types, the required fields, the description, the
// default and the enum of the tags.
func TestStructSchemaCarriesTypesRequiredDescriptionDefaultAndEnum(t *testing.T) {
	t.Parallel()
	sh, err := entityext.NewShape[schemaSample](nil)
	if err != nil {
		t.Fatal(err)
	}
	schema := schemaOf(t, sh)
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("top level: %v", schema)
	}
	if req, _ := json.Marshal(schema["required"]); string(req) != `["name"]` {
		t.Fatalf("required = %s", req)
	}
	p := props(t, schema)
	if _, ok := p["Internal"]; ok {
		t.Error("a `json:\"-\"` field is in the schema")
	}
	if len(p) != 9 {
		t.Fatalf("properties: %v", p)
	}
	for name, typ := range map[string]string{"name": "string", "mode": "string", "retries": "integer", "ratio": "number", "secure": "boolean", "level": "integer"} {
		if p[name]["type"] != typ {
			t.Errorf("%s: type %v, want %s", name, p[name]["type"], typ)
		}
	}
	if p["name"]["description"] != "The display name" || p["mode"]["description"] != "How to log in" {
		t.Errorf("descriptions: %v %v", p["name"], p["mode"])
	}
	if got, _ := json.Marshal(p["mode"]["enum"]); string(got) != `["basic","token"]` {
		t.Errorf("mode enum = %s", got)
	}
	if got, _ := json.Marshal(p["level"]["enum"]); string(got) != `[1,2,3]` {
		t.Errorf("level enum = %s", got)
	}
	if p["mode"]["default"] != "basic" || p["retries"]["default"] != float64(3) || p["secure"]["default"] != true {
		t.Errorf("defaults: %v %v %v", p["mode"]["default"], p["retries"]["default"], p["secure"]["default"])
	}
	// A slice, a map and a pointer to a struct accept null; the nested struct rejects an unknown field.
	if got, _ := json.Marshal(p["tags"]["type"]); string(got) != `["array","null"]` {
		t.Errorf("tags type = %s", got)
	}
	if got, _ := json.Marshal(p["labels"]["type"]); string(got) != `["object","null"]` {
		t.Errorf("labels type = %s", got)
	}
	if got, _ := json.Marshal(p["mirror"]["type"]); string(got) != `["object","null"]` {
		t.Errorf("mirror type = %s", got)
	}
	if p["tags"]["items"].(map[string]any)["type"] != "string" {
		t.Errorf("tags items: %v", p["tags"]["items"])
	}
	mp := props(t, p["mirror"])
	if mp["host"]["description"] != "Where to connect" || p["mirror"]["additionalProperties"] != false {
		t.Errorf("mirror: %v", p["mirror"])
	}
	// Properties lists the top-level fields in name order with their types.
	want := []entityext.Property{
		{Name: "labels", Type: "object"}, {Name: "level", Type: "integer"}, {Name: "mirror", Type: "object"},
		{Name: "mode", Type: "string"}, {Name: "name", Type: "string"}, {Name: "ratio", Type: "number"},
		{Name: "retries", Type: "integer"}, {Name: "secure", Type: "boolean"}, {Name: "tags", Type: "array"},
	}
	if got := sh.Properties(); !slices.Equal(got, want) {
		t.Errorf("properties = %v", got)
	}
}

func TestNewShapeRejectsWhatItCannotDescribe(t *testing.T) {
	t.Parallel()
	type embedded struct{ mirror }
	type customJSON struct {
		At json.RawMessage `json:"at"`
	}
	type badDefault struct {
		N int `json:"n" default:"x"`
	}
	type defaultOutsideEnum struct {
		M string `json:"m" enum:"a,b" default:"c"`
	}
	type enumOfASlice struct {
		M []string `json:"m" enum:"a"`
	}
	type intKeyMap struct {
		M map[int]string `json:"m"`
	}
	type twice struct {
		A string `json:"B"`
		B string
	}
	type ifaceField struct {
		V any `json:"v"`
	}
	cases := map[string]func() error{
		"not a struct":            func() error { _, err := entityext.NewShape[string](nil); return err },
		"embedded field":          func() error { _, err := entityext.NewShape[embedded](nil); return err },
		"type with its own JSON":  func() error { _, err := entityext.NewShape[customJSON](nil); return err },
		"default of a wrong type": func() error { _, err := entityext.NewShape[badDefault](nil); return err },
		"default outside enum":    func() error { _, err := entityext.NewShape[defaultOutsideEnum](nil); return err },
		"enum of a slice":         func() error { _, err := entityext.NewShape[enumOfASlice](nil); return err },
		"map with an int key":     func() error { _, err := entityext.NewShape[intKeyMap](nil); return err },
		"a name used twice":       func() error { _, err := entityext.NewShape[twice](nil); return err },
		"an interface field":      func() error { _, err := entityext.NewShape[ifaceField](nil); return err },
	}
	for name, build := range cases {
		if err := build(); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

func TestShapeEnumIsCheckedOnAWrite(t *testing.T) {
	t.Parallel()
	sh, err := entityext.NewShape[schemaSample](nil)
	if err != nil {
		t.Fatal(err)
	}
	for in, ok := range map[string]bool{
		`{"name":"n","mode":"token","level":2}`: true,
		`{"name":"n","mode":"other"}`:           false,
		`{"name":"n","level":9}`:                false,
		`{"name":"n","mirror":{"host":"h"}}`:    true,
		`{"name":"n","mirror":{}}`:              false,
		`{"name":"n","labels":{"a":"b"}}`:       true,
	} {
		err := sh.Validate(json.RawMessage(in))
		if ok && err != nil {
			t.Errorf("%s: %v", in, err)
		}
		if !ok && err == nil {
			t.Errorf("%s is accepted", in)
		}
	}
}
