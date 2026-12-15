package main

import (
	"fmt"
	"strings"
)

// patchValueInner returns T of `patch.Value[T]`.
func patchValueInner(goType string) (string, bool) {
	rest, ok := strings.CutPrefix(goType, "patch.Value[")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(rest, "]")
}

// resolvedScalar returns the type and format of a property, following `$ref` and the first `allOf`
// member. It returns "" when the type is not stated.
func resolvedScalar(schemas object, p object) (typ, format string) {
	for range 8 {
		if t, ok := p["type"].(string); ok {
			f, _ := p["format"].(string)
			return t, f
		}
		if ref, ok := p["$ref"].(string); ok {
			p, _ = schemas[strings.TrimPrefix(ref, schemaRefPfx)].(object)
			continue
		}
		members, _ := p["allOf"].([]any)
		if len(members) == 0 {
			return "", ""
		}
		p, _ = members[0].(object)
	}
	return "", ""
}

// goScalar is the Go type that holds a schema scalar of the given type and format. A string with a
// format is left to the format, so it has no entry.
func goScalar(typ, format string) string {
	switch typ {
	case "integer":
		switch format {
		case "int64":
			return "int64"
		case "int32":
			return "int32"
		}
		return "int"
	case "boolean":
		return "bool"
	case "number":
		if format == "float" {
			return "float32"
		}
		return "float64"
	}
	return ""
}

// goTypeProblems checks that the `x-go-type` of a property holds the type of its schema: for an
// update field `patch.Value[T]`, T is the Go type of the schema scalar, and a schema string is not
// a number or a boolean. A mismatch makes the validator rules and the stored value read another type.
func goTypeProblems(schemas object, where string, p object) []string {
	goType, _ := p["x-go-type"].(string)
	inner, ok := patchValueInner(goType)
	if !ok {
		return nil
	}
	typ, format := resolvedScalar(schemas, p)
	want := goScalar(typ, format)
	numeric := map[string]bool{"int": true, "int8": true, "int16": true, "int32": true, "int64": true, "float32": true, "float64": true, "bool": true}
	switch {
	case want != "" && inner != want:
		return []string{fmt.Sprintf("openapi: %s: x-go-type %s does not hold the schema type %s (format %q): use patch.Value[%s]", where, goType, typ, format, want)}
	case want == "" && typ == "string" && numeric[inner]:
		return []string{fmt.Sprintf("openapi: %s: x-go-type %s does not hold the schema type string", where, goType)}
	}
	return nil
}

// decimalSchema is the REST schema of a fixed-point number. oapi-codegen makes it a string and
// ignores its `pattern`, so a request field of it needs the `decimal` validate rule.
const decimalSchema = "Decimal"

// decimalRule is the name of the rule internal/api/validate registers for it.
const decimalRule = "decimal"

// refsDecimal reports whether a property is a Decimal, or a list of them.
func refsDecimal(p object) (isDecimal, isList bool) {
	is := func(o object) bool {
		if ref, ok := o["$ref"].(string); ok {
			return strings.TrimPrefix(ref, schemaRefPfx) == decimalSchema
		}
		for _, key := range []string{"allOf", "anyOf"} {
			members, _ := o[key].([]any)
			for _, m := range members {
				if mo, ok := m.(object); ok && mo["$ref"] == schemaRefPfx+decimalSchema {
					return true
				}
			}
		}
		return false
	}
	if is(p) {
		return true, false
	}
	items, _ := p["items"].(object)
	return is(items), true
}

// decimalTagProblems checks that a request field of the Decimal schema carries the `decimal`
// rule, after `dive` for a list.
func decimalTagProblems(where string, p object, required bool) []string {
	isDecimal, isList := refsDecimal(p)
	if !isDecimal {
		return nil
	}
	extra, _ := p["x-oapi-codegen-extra-tags"].(object)
	tag, _ := extra[tagKey].(string)
	rules := strings.Split(tag, ",")
	want := "decimal"
	if isList {
		want = "dive,decimal"
	}
	suggested := "omitnil," + want
	if required {
		suggested = want
	}
	if !strings.Contains(","+strings.Join(rules, ",")+",", ","+want+",") {
		return []string{fmt.Sprintf("openapi: %s: a Decimal field needs `%s` in the %s tag (%s), or a malformed number is accepted", where, want, tagKey, suggested)}
	}
	return nil
}
