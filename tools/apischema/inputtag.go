package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// tagKey is the key of the struct tag that holds the input rule.
const tagKey = "validate"

// bound is one end of a range: the value as written, and whether it is stated.
type bound struct {
	val string
	set bool
}

// tagRange is what a validate tag states: the bounds and whether it dives into a list.
type tagRange struct {
	lo, hi bound
	dive   bool
}

// parseTag reads min, gte, max, lte, len and dive from a validate tag value.
func parseTag(tag string) tagRange {
	var r tagRange
	for _, tok := range strings.Split(tag, ",") {
		name, val, _ := strings.Cut(tok, "=")
		switch name {
		case "min", "gte":
			r.lo = bound{val, true}
		case "max", "lte":
			r.hi = bound{val, true}
		case "len":
			r.lo, r.hi = bound{val, true}, bound{val, true}
		case "dive":
			r.dive = true
		}
	}
	return r
}

// docKeys are the documented bound keys of a property type: the length of a string,
// the value of a number, the item count of a list.
func docKeys(typ string) ([2]string, bool) {
	switch typ {
	case "string":
		return [2]string{"minLength", "maxLength"}, true
	case "integer", "number":
		return [2]string{"minimum", "maximum"}, true
	case "array":
		return [2]string{"minItems", "maxItems"}, true
	}
	return [2]string{}, false
}

func sameNumber(a, b string) bool {
	x, errA := strconv.ParseFloat(a, 64)
	y, errB := strconv.ParseFloat(b, 64)
	return errA == nil && errB == nil && x == y
}

// boundLabel names a bound in a problem: the property, the documented key (maxLength)
// and the tag name (max).
type boundLabel struct{ where, key, name string }

// compareBound reports a documented bound and a tag bound that are not both stated or
// not equal.
func compareBound(l boundLabel, doc, tag bound) string {
	where, key, name := l.where, l.key, l.name
	switch {
	case doc.set && !tag.set:
		return fmt.Sprintf("openapi: %s: %s %s has no %s in the %s tag", where, key, doc.val, name, tagKey)
	case !doc.set && tag.set:
		return fmt.Sprintf("openapi: %s: the %s tag has %s=%s but the schema has no %s", where, tagKey, name, tag.val, key)
	case doc.set && !sameNumber(doc.val, tag.val):
		return fmt.Sprintf("openapi: %s: %s %s differs from %s=%s of the %s tag", where, key, doc.val, name, tag.val, tagKey)
	}
	return ""
}

// tagExempt are the request schemas whose bounds a validate tag does not state, with the
// reason.
func tagExempt() map[string]string {
	return map[string]string{
		"PageInput": "pageinput.Args.Page rejects a negative limit or offset with the pagination error code",
	}
}

// inputTagProblems checks the properties of the schemas a request body reaches in the
// new sources: a documented bound and the validate tag (`x-oapi-codegen-extra-tags`)
// state the same bound, and a list of objects dives.
func inputTagProblems(doc object) []string {
	comps, _ := doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	seeds := map[string]bool{}
	paths, _ := doc["paths"].(object)
	for _, p := range paths {
		item, _ := p.(object)
		for m, op := range item {
			operation, _ := op.(object)
			if err := schemaRefs(operation["requestBody"], seeds); isMethod(m) && err != nil {
				return []string{"openapi: request body: " + err.Error()}
			}
		}
	}
	reached, err := schemaClosure(schemas, seeds)
	if err != nil {
		return []string{"openapi: request body: " + err.Error()}
	}
	exempt := tagExempt()
	var out []string
	for _, sn := range sortedKeys(schemas) {
		if _, skip := exempt[sn]; skip || !reached[sn] {
			continue
		}
		s, _ := schemas[sn].(object)
		props, _ := s["properties"].(object)
		for _, pn := range sortedKeys(props) {
			p, _ := props[pn].(object)
			out = append(out, propertyTagProblems(schemas, sn+"."+pn, p)...)
		}
	}
	return out
}

func propertyTagProblems(schemas object, where string, p object) []string {
	extra, _ := p["x-oapi-codegen-extra-tags"].(object)
	tag, hasTag := extra[tagKey].(string)
	t := parseTag(tag)
	typ := fmt.Sprint(p["type"])
	var out []string
	if keys, ok := docKeys(typ); ok {
		loKey, hiKey := keys[0], keys[1]
		docBound := func(key string) bound {
			v, set := p[key]
			return bound{fmt.Sprint(v), set}
		}
		lo, hi := docBound(loKey), docBound(hiKey)
		if hasTag || lo.set || hi.set {
			for _, m := range []string{compareBound(boundLabel{where, loKey, "min"}, lo, t.lo), compareBound(boundLabel{where, hiKey, "max"}, hi, t.hi)} {
				if m != "" {
					out = append(out, m)
				}
			}
		}
	}
	if typ == "array" && itemsAreObjects(schemas, p) && !t.dive {
		out = append(out, fmt.Sprintf("openapi: %s: a list of objects needs `dive` in the %s tag, or its items are not checked", where, tagKey))
	}
	return out
}

func itemsAreObjects(schemas, p object) bool {
	items, _ := p["items"].(object)
	if ref, ok := items["$ref"].(string); ok {
		items, _ = schemas[strings.TrimPrefix(ref, schemaRefPfx)].(object)
	}
	return items["type"] == "object"
}

// gqlInputTagProblems reports an input field that is a list of input objects without
// `dive` in its `@goTag(key: "validate")`: the elements would not be checked.
func gqlInputTagProblems(doc *ast.SchemaDocument) []string {
	var out []string
	for _, d := range doc.Definitions {
		if d.Kind != ast.InputObject {
			continue
		}
		for _, f := range d.Fields {
			if f.Type.Elem == nil {
				continue
			}
			elem := doc.Definitions.ForName(f.Type.Elem.NamedType)
			if elem == nil || elem.Kind != ast.InputObject {
				continue
			}
			if !gqlTagDives(f) {
				out = append(out, fmt.Sprintf("graphql: %s.%s: a list of input objects needs `dive` in @goTag(key: %q), or its elements are not checked", d.Name, f.Name, tagKey))
			}
		}
	}
	return out
}

func gqlTagDives(f *ast.FieldDefinition) bool {
	for _, dir := range f.Directives {
		if dir.Name != "goTag" {
			continue
		}
		key, value := dir.Arguments.ForName("key"), dir.Arguments.ForName("value")
		if key != nil && value != nil && key.Value.Raw == tagKey && parseTag(value.Value.Raw).dive {
			return true
		}
	}
	return false
}
