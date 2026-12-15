package main

import (
	"strings"
	"testing"
)

func TestGoTypeHoldsTheSchemaType(t *testing.T) {
	schemas := object{"BigInt": object{"type": "integer", "format": "int64"}}
	bigRef := object{"allOf": []any{object{"$ref": schemaRefPfx + "BigInt"}}}
	cases := []struct {
		name   string
		prop   object
		goType string
		want   string
	}{
		{"int64 behind a ref", bigRef, "patch.Value[int64]", ""},
		{"int64 as string", bigRef, "patch.Value[string]", "patch.Value[int64]"},
		{"int64 as int", bigRef, "patch.Value[int]", "patch.Value[int64]"},
		{"plain integer", object{"type": "integer"}, "patch.Value[int]", ""},
		{"boolean as string", object{"type": "boolean"}, "patch.Value[string]", "patch.Value[bool]"},
		{"string as bool", object{"type": "string"}, "patch.Value[bool]", "does not hold the schema type string"},
		{"string", object{"type": "string"}, "patch.Value[string]", ""},
		{"list is left alone", object{"type": "array"}, "patch.Value[[]string]", ""},
	}
	for _, c := range cases {
		p := object{"x-go-type": c.goType}
		for k, v := range c.prop {
			p[k] = v
		}
		got := strings.Join(goTypeProblems(schemas, "S.f", p), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
