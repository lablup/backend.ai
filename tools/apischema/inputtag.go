package main

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/99designs/gqlgen/codegen/templates"
	"github.com/go-playground/validator/v10"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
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

// isCrossFieldRule reports whether name is a validator rule that reads a sibling field. A single
// value has no parent, so these are left out of the try; any other name is tried, and a misspelled
// one panics.
func isCrossFieldRule(name string) bool {
	kind, rule, ok := strings.Cut(name, "_")
	if !ok || (kind != "required" && kind != "excluded") {
		return false
	}
	return slices.Contains([]string{"if", "unless", "with", "with_all", "without", "without_all"}, rule)
}

// tagSyntaxProblem returns why validator cannot use the tag value, or "". validator panics
// on a rule name it does not know and on a parameter it cannot read, at the first request;
// here the panic is caught. sample is a value of the Go type of the field.
func tagSyntaxProblem(tag string, sample any) (problem string) {
	defer func() {
		if r := recover(); r != nil {
			problem = fmt.Sprint(r)
		}
	}()
	// A rule that reads another field of the struct (`required_without_all=A B`) has no parent
	// in a single value, so it is left out of the try.
	rules := slices.DeleteFunc(strings.Split(tag, ","), func(r string) bool {
		name, _, _ := strings.Cut(r, "=")
		return isCrossFieldRule(name)
	})
	if len(rules) == 0 {
		return ""
	}
	v := validator.New(validator.WithRequiredStructEnabled())
	// The rule of the REST Decimal schema is registered by internal/api/validate.
	if err := v.RegisterValidation(decimalRule, func(validator.FieldLevel) bool { return true }); err != nil {
		return err.Error()
	}
	// The rule of the name of a network driver is registered by internal/api/validate too.
	if err := v.RegisterValidation("network_driver_name", func(validator.FieldLevel) bool { return true }); err != nil {
		return err.Error()
	}
	_ = v.Var(sample, strings.Join(rules, ","))
	return ""
}

// structSlice is a list of one struct whose fields carry the given Go names, so a rule
// that names an element field (`unique=ID`) can be tried.
func structSlice(names []string) any {
	fields := make([]reflect.StructField, 0, len(names))
	for _, n := range names {
		fields = append(fields, reflect.StructField{Name: n, Type: reflect.TypeOf("")})
	}
	st := reflect.StructOf(fields)
	return reflect.Append(reflect.MakeSlice(reflect.SliceOf(st), 0, 1), reflect.New(st).Elem()).Interface()
}

// restSample is a value of the Go type oapi-codegen makes of a property. A list of objects
// has the fields of the object, named as oapi-codegen names them.
func restSample(schemas object, p object) any {
	typ := fmt.Sprint(p["type"])
	if typ == "array" && itemsAreObjects(schemas, p) {
		items, _ := p["items"].(object)
		if ref, ok := items["$ref"].(string); ok {
			items, _ = schemas[strings.TrimPrefix(ref, schemaRefPfx)].(object)
		}
		props, _ := items["properties"].(object)
		names := make([]string, 0, len(props))
		for _, n := range sortedKeys(props) {
			names = append(names, codegen.SchemaNameToTypeName(n))
		}
		return structSlice(names)
	}
	switch typ {
	case "string":
		return "a"
	case "integer":
		return 1
	case "number":
		return 1.5
	case "boolean":
		return true
	case "array":
		return []string{"a"}
	}
	return struct{}{}
}

// gqlSample is a value of the Go type gqlgen makes of an input field type.
func gqlSample(doc *ast.SchemaDocument, t *ast.Type) any {
	if t.Elem != nil {
		if d := doc.Definitions.ForName(t.Elem.NamedType); d != nil && d.Kind == ast.InputObject {
			names := make([]string, 0, len(d.Fields))
			for _, f := range d.Fields {
				names = append(names, templates.ToGo(f.Name))
			}
			return structSlice(names)
		}
		return []string{"a"}
	}
	switch t.NamedType {
	case "Int":
		return 1
	case "Float":
		return 1.5
	case "Boolean":
		return true
	}
	if d := doc.Definitions.ForName(t.NamedType); d != nil && d.Kind == ast.InputObject {
		return struct{}{}
	}
	return "a"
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
	out := topLevelListProblems(paths, schemas)
	for _, sn := range sortedKeys(schemas) {
		s, _ := schemas[sn].(object)
		props := inlineProps(s)
		required := requiredNames(s)
		_, skip := exempt[sn]
		if reached[sn] && fmt.Sprint(s["maxProperties"]) == "1" {
			out = append(out, restOneOfProblems(sn, s, props)...)
		} else if reached[sn] && isScopeInput(sn) && len(props) > 0 && len(required) == 0 {
			out = append(out, restScopeProblems(schemas, sn, props)...)
		}
		for _, pn := range sortedKeys(props) {
			p, _ := props[pn].(object)
			out = append(out, goTypeProblems(schemas, sn+"."+pn, p)...)
			extra, _ := p["x-oapi-codegen-extra-tags"].(object)
			if tag, ok := extra[tagKey].(string); ok {
				if msg := tagSyntaxProblem(tag, restSample(schemas, p)); msg != "" {
					out = append(out, fmt.Sprintf("openapi: %s.%s: the %s tag %q is not usable: %s", sn, pn, tagKey, tag, msg))
				}
				out = append(out, crossFieldNameProblems("openapi", sn+"."+pn, tag, sortedKeys(props))...)
			}
			if !skip && reached[sn] {
				out = append(out, propertyTagProblems(schemas, sn+"."+pn, p)...)
				out = append(out, decimalTagProblems(sn+"."+pn, p, required[pn])...)
				if required[pn] {
					if msg := requiredTagProblem(schemas, sn+"."+pn, p); msg != "" {
						out = append(out, msg)
					}
				}
			}
		}
	}
	return out
}

// restScopeProblems checks a request scope schema whose properties are all optional.
func restScopeProblems(schemas object, name string, props object) []string {
	fields := make([]oneOfField, 0, len(props))
	singleIDs := true
	for _, pn := range sortedKeys(props) {
		p, _ := props[pn].(object)
		extra, _ := p["x-oapi-codegen-extra-tags"].(object)
		tag, _ := extra[tagKey].(string)
		fields = append(fields, oneOfField{name: pn, tag: tag})
		singleIDs = singleIDs && fmt.Sprint(p["type"]) != "array"
	}
	return scopeProblems("openapi", name, fields, singleIDs)
}

// restOneOfProblems checks a request schema with `maxProperties: 1`: it states
// `minProperties: 1` too, and each property carries the tags of an exactly-one input.
func restOneOfProblems(name string, s, props object) []string {
	var out []string
	if fmt.Sprint(s["minProperties"]) != "1" {
		out = append(out, fmt.Sprintf("openapi: %s: an exactly-one schema (maxProperties: 1) needs minProperties: 1", name))
	}
	fields := make([]oneOfField, 0, len(props))
	for _, pn := range sortedKeys(props) {
		p, _ := props[pn].(object)
		extra, _ := p["x-oapi-codegen-extra-tags"].(object)
		tag, _ := extra[tagKey].(string)
		fields = append(fields, oneOfField{name: pn, tag: tag})
	}
	return append(out, oneOfProblems("openapi", name, fields)...)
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
	if omitsRequiredWithout(tag) {
		out = append(out, fmt.Sprintf("openapi: %s: `omitnil` or `omitempty` in the validate tag skips `required_without`, so a request with none of the fields is accepted", where))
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
		if d.Directives.ForName("oneOf") != nil {
			fields := make([]oneOfField, 0, len(d.Fields))
			for _, f := range d.Fields {
				tag, _ := gqlValidateTag(f)
				fields = append(fields, oneOfField{name: f.Name, tag: tag})
			}
			out = append(out, oneOfProblems("graphql", d.Name, fields)...)
		} else if isScopeInput(d.Name) && len(d.Fields) > 0 {
			optional, singleIDs := true, true
			fields := make([]oneOfField, 0, len(d.Fields))
			for _, f := range d.Fields {
				optional = optional && !f.Type.NonNull
				singleIDs = singleIDs && f.Type.Elem == nil
				tag, _ := gqlValidateTag(f)
				fields = append(fields, oneOfField{name: f.Name, tag: tag})
			}
			if optional {
				out = append(out, scopeProblems("graphql", d.Name, fields, singleIDs)...)
			}
		}
		for _, f := range d.Fields {
			if tag, ok := gqlValidateTag(f); ok {
				if msg := tagSyntaxProblem(tag, gqlSample(doc, f.Type)); msg != "" {
					out = append(out, fmt.Sprintf("graphql: %s.%s: the @goTag %s %q is not usable: %s", d.Name, f.Name, tagKey, tag, msg))
				}
			}
			if tag, ok := gqlValidateTag(f); ok {
				names := make([]string, len(d.Fields))
				for i, o := range d.Fields {
					names[i] = o.Name
				}
				out = append(out, crossFieldNameProblems("graphql", d.Name+"."+f.Name, tag, names)...)
			}
			if msg := gqlRequiredTagProblem(d, f); msg != "" {
				out = append(out, msg)
			}
			if tag, _ := gqlValidateTag(f); omitsRequiredWithout(tag) {
				out = append(out, fmt.Sprintf("graphql: %s.%s: `omitnil` or `omitempty` in @goTag(key: %q) skips `required_without`, so an input with none of the fields is accepted", d.Name, f.Name, tagKey))
			}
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

// gqlRequiredTagProblem reports an input field of type `UUID!` with no default whose
// `@goTag(key: "validate")` has no `required`: the Go type holds the nil UUID for a value
// that is left out or sent as the nil UUID, and only the tag answers 400, as the REST
// request does. A missing non-null input object or scalar is rejected by the GraphQL layer.
func gqlRequiredTagProblem(d *ast.Definition, f *ast.FieldDefinition) string {
	if f.Type.Elem != nil || !f.Type.NonNull || f.Type.NamedType != "UUID" || f.DefaultValue != nil {
		return ""
	}
	tag, _ := gqlValidateTag(f)
	if skipsRequired(tag) {
		return fmt.Sprintf("graphql: %s.%s: `omitnil` or `omitempty` in @goTag(key: %q) skips `required`, so the nil UUID is accepted", d.Name, f.Name, tagKey)
	}
	if slices.Contains(strings.Split(tag, ","), "required") {
		return ""
	}
	return fmt.Sprintf("graphql: %s.%s: a UUID! input field needs `required` in @goTag(key: %q), or the nil UUID is accepted", d.Name, f.Name, tagKey)
}

// omitsRequiredWithout reports a validate tag that has a `required_*` rule after `omitnil` or
// `omitempty` (before them it runs): the validator stops at the omit rule for a nil value, so the rule never runs.
func omitsRequiredWithout(tag string) bool {
	rules := strings.Split(tag, ",")
	omit := slices.IndexFunc(rules, func(r string) bool { return r == "omitnil" || r == "omitempty" })
	if omit < 0 {
		return false
	}
	return slices.ContainsFunc(rules[omit+1:], func(r string) bool { return strings.HasPrefix(r, "required_") })
}

// skipsRequired reports whether a validate tag has `required` together with `omitnil` or
// `omitempty`: the validator stops at the omit rule for a zero value, so `required` never runs.
func skipsRequired(tag string) bool {
	rules := strings.Split(tag, ",")
	return slices.Contains(rules, "required") && (slices.Contains(rules, "omitnil") || slices.Contains(rules, "omitempty"))
}

// gqlValidateTag returns the value of the @goTag(key: "validate") of an input field.
func gqlValidateTag(f *ast.FieldDefinition) (string, bool) {
	return directiveValidateTag(f.Directives)
}

// directiveValidateTag returns the value of the @goTag(key: "validate") among the directives.
func directiveValidateTag(dirs ast.DirectiveList) (string, bool) {
	for _, dir := range dirs {
		if dir.Name != "goTag" {
			continue
		}
		key, value := dir.Arguments.ForName("key"), dir.Arguments.ForName("value")
		if key != nil && value != nil && key.Value.Raw == tagKey {
			return value.Value.Raw, true
		}
	}
	return "", false
}

func gqlTagDives(f *ast.FieldDefinition) bool {
	tag, ok := gqlValidateTag(f)
	return ok && parseTag(tag).dive
}

// requiredNames returns the names a schema requires: its own `required` list and the lists
// of the inline members of its `allOf`.
func requiredNames(s object) map[string]bool {
	out := map[string]bool{}
	add := func(o object) {
		list, _ := o["required"].([]any)
		for _, n := range list {
			if name, ok := n.(string); ok {
				out[name] = true
			}
		}
	}
	add(s)
	members, _ := s["allOf"].([]any)
	for _, m := range members {
		if o, ok := m.(object); ok {
			add(o)
		}
	}
	return out
}

// zeroWhenLeftOut tells whether the generated Go type of the property holds a zero value
// the handler cannot tell from a sent value: a UUID, or an object (an inline one, or a
// `$ref` to an object schema). A `$ref` to an enum or to a string schema is left to its own
// rule.
func zeroWhenLeftOut(schemas object, p object) bool {
	if ref := refName(p); ref != "" {
		target, _ := schemas[ref].(object)
		return zeroWhenLeftOut(schemas, target)
	}
	if p["format"] == "uuid" {
		return true
	}
	if p["type"] == "object" {
		return true
	}
	_, hasProps := p["properties"]
	_, hasAllOf := p["allOf"]
	return hasProps || hasAllOf
}

// requiredTagProblem returns why a required property of a request schema is not enforced, or
// "". The generated Go type of a UUID or of an object holds the zero value for a property the
// client left out, so the handler cannot tell it from a value; the tag `required` rejects
// the zero value with a 400 for every operation that takes the schema.
func requiredTagProblem(schemas object, where string, p object) string {
	if !zeroWhenLeftOut(schemas, p) {
		return ""
	}
	extra, _ := p["x-oapi-codegen-extra-tags"].(object)
	tag, _ := extra[tagKey].(string)
	if skipsRequired(tag) {
		return fmt.Sprintf("openapi: %s: `omitnil` or `omitempty` in the validate tag skips `required`, so the zero value is accepted", where)
	}
	if slices.Contains(strings.Split(tag, ","), "required") {
		return ""
	}
	return fmt.Sprintf("openapi: %s: a required UUID or object property needs the validate tag required (it is the zero value when left out)", where)
}

// crossFieldNameProblems reports a name in a rule that reads other fields
// (`required_without_all=A B`, `excluded_with=A`) that is not the Go field name of a
// sibling: the validator finds a field by that exact name, so a wrong one never matches
// or fails at run time. names are the schema names of the fields of the input.
func crossFieldNameProblems(lang, where, tag string, names []string) []string {
	goNames := make([]string, len(names))
	for i, n := range names {
		goNames[i] = goName(lang, n)
	}
	var out []string
	for _, rule := range strings.Split(tag, ",") {
		name, val, _ := strings.Cut(rule, "=")
		if !strings.HasPrefix(name, "required_with") && !strings.HasPrefix(name, "excluded_with") {
			continue
		}
		for _, ref := range strings.Fields(val) {
			if !slices.Contains(goNames, ref) {
				out = append(out, fmt.Sprintf("%s: %s: `%s` names %q, which is not the Go name of a field of the input (%s)", lang, where, name, ref, strings.Join(goNames, " ")))
			}
		}
	}
	return out
}
