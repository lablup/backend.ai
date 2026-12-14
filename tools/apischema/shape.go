package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ettle/strcase"
	"github.com/vektah/gqlparser/v2/ast"
)

// The shape of a GraphQL type and of an OpenAPI schema is the common form the filter rules
// and the GraphQL to REST comparison read. A field is compared by name, type, default,
// validate tag and whether it is required.

const (
	kindInput  = "input"
	kindObject = "object"
	kindEnum   = "enum"

	suffixFilter   = "Filter"
	suffixRelation = "RelationFilter"
	suffixEnum     = "EnumFilter"
)

// shape is one field. Type is the GraphQL spelling with the inner non-null left out:
// `String`, `UUID`, `DomainFilter`, `[DomainDesiredState]`.
type shape struct {
	Name     string
	Type     string
	Default  string
	Tag      string
	Required bool
}

// shapeType is a named type. REST Parents are the `$ref` members of an `allOf`; Fields are
// the fields written in the type itself.
type shapeType struct {
	Kind    string
	Fields  []shape
	Parents []string
	Values  []string
	Node    bool
}

// purgedID is the Relay ID an unlink payload carries for a client to delete the relation
// from its store. Only the GraphQL layer makes it.
const purgedID = "purgedId"

// restRenames and the drop of a Node `id` are the intended differences between the two
// schemas: the GraphQL `entityId` is the REST `id` (uuid), the GraphQL `id` of a Node
// and the `purgedId` of an unlink payload are Relay IDs that REST has no counterpart of, and a
// GraphQL object field with arguments (a list under a parent) has no REST property.
func restRenames() map[string]string {
	return map[string]string{"entityId": "id"}
}

// restName is the REST name of a GraphQL field: snake_case, and `AND`, `OR`, `NOT` as they are.
func restName(gql string) string {
	if to, ok := restRenames()[gql]; ok {
		return to
	}
	if gql == strings.ToUpper(gql) {
		return gql
	}
	return strcase.ToSnake(gql)
}

func gqlTypeName(t *ast.Type) string {
	if t.Elem != nil {
		return "[" + gqlTypeName(t.Elem) + "]"
	}
	if t.NamedType == "JSON" {
		// REST writes a JSON value as an object property.
		return "Object"
	}
	return t.NamedType
}

// gqlShapes reads the object, input and enum types of a document.
func gqlShapes(doc *ast.SchemaDocument) map[string]*shapeType {
	out := map[string]*shapeType{}
	nodes := map[string]bool{}
	for _, d := range doc.Definitions {
		if d.Kind == ast.Object && slices.Contains(d.Interfaces, "Node") {
			nodes[d.Name] = true
		}
	}
	for _, d := range doc.Definitions {
		t := &shapeType{}
		switch d.Kind {
		case ast.Object:
			t.Kind = kindObject
			t.Node = slices.Contains(d.Interfaces, "Node")
		case ast.InputObject:
			t.Kind = kindInput
		case ast.Enum:
			t.Kind = kindEnum
			for _, v := range d.EnumValues {
				t.Values = append(t.Values, strings.ToLower(v.Name))
			}
		default:
			continue
		}
		for _, f := range d.Fields {
			if d.Kind == ast.Object && len(f.Arguments) > 0 {
				// A field of an object that takes arguments is a list under a parent, which a
				// REST entity does not carry.
				continue
			}
			if d.Kind == ast.Object && f.Type.Elem == nil && nodes[f.Type.NamedType] {
				// A field that refers to another entity is read through that entity, which a
				// REST entity does not carry.
				continue
			}
			s := shape{Name: f.Name, Type: gqlTypeName(f.Type), Required: f.Type.NonNull}
			if d.Kind == ast.InputObject {
				s.Required = required(f.Type, f.DefaultValue)
			}
			if f.DefaultValue != nil {
				s.Default = f.DefaultValue.String()
			}
			s.Tag, _ = gqlValidateTag(f)
			t.Fields = append(t.Fields, s)
		}
		out[d.Name] = t
	}
	return out
}

// inlineProps returns the properties of a schema and of the inline members of its `allOf`.
func inlineProps(s object) object {
	out := object{}
	collect := func(o object) {
		props, _ := o["properties"].(object)
		for k, v := range props {
			out[k] = v
		}
	}
	collect(s)
	members, _ := s["allOf"].([]any)
	for _, m := range members {
		if o, ok := m.(object); ok {
			collect(o)
		}
	}
	return out
}

// restTypeName is the GraphQL spelling of the type of a property.
func restTypeName(p object) string {
	if ref := refName(p); ref != "" {
		return ref
	}
	for _, key := range []string{"anyOf", "allOf", "oneOf"} {
		list, _ := p[key].([]any)
		for _, e := range list {
			if o, ok := e.(object); ok && o["type"] != "null" {
				return restTypeName(o)
			}
		}
	}
	switch fmt.Sprint(p["type"]) {
	case "array":
		items, _ := p["items"].(object)
		return "[" + restTypeName(items) + "]"
	case "integer":
		return "Int"
	case "number":
		return "Float"
	case "boolean":
		return "Boolean"
	case "string":
		switch p["format"] {
		case "uuid":
			return "UUID"
		case "date-time":
			return "DateTime"
		}
		return "String"
	}
	return "Object"
}

// restShapes reads the schemas of a document.
func restShapes(schemas object) map[string]*shapeType {
	out := map[string]*shapeType{}
	for _, name := range sortedKeys(schemas) {
		s, _ := schemas[name].(object)
		t := &shapeType{Kind: kindObject}
		if enum, ok := s["enum"].([]any); ok {
			t.Kind = kindEnum
			for _, v := range enum {
				t.Values = append(t.Values, fmt.Sprint(v))
			}
			out[name] = t
			continue
		}
		if s["type"] != "object" && s["allOf"] == nil {
			continue
		}
		req := map[string]bool{}
		members, _ := s["allOf"].([]any)
		for _, m := range append([]any{s}, members...) {
			o, _ := m.(object)
			if ref := refName(o); ref != "" {
				t.Parents = append(t.Parents, ref)
			}
			list, _ := o["required"].([]any)
			for _, r := range list {
				req[fmt.Sprint(r)] = true
			}
		}
		props := inlineProps(s)
		for _, pn := range sortedKeys(props) {
			p, _ := props[pn].(object)
			f := shape{Name: pn, Type: restTypeName(p), Required: req[pn]}
			if extra, ok := p["x-oapi-codegen-extra-tags"].(object); ok {
				f.Tag, _ = extra[tagKey].(string)
			}
			t.Fields = append(t.Fields, f)
		}
		out[name] = t
	}
	return out
}

// flatFields returns the fields of a type and of its parents, the parents first.
func flatFields(types map[string]*shapeType, name string, seen map[string]bool) []shape {
	t := types[name]
	if t == nil || seen[name] {
		return nil
	}
	seen[name] = true
	var out []shape
	for _, p := range t.Parents {
		out = append(out, flatFields(types, p, seen)...)
	}
	return append(out, t.Fields...)
}

// fieldDiffs matches the fields of got to those of want by name and returns a problem for
// each field of want that got lacks, and for each pair the cmp function finds different.
func fieldDiffs(where string, want, got []shape, cmp func(w, g shape) string) []string {
	have := map[string]shape{}
	for _, g := range got {
		have[g.Name] = g
	}
	var out []string
	for _, w := range want {
		g, ok := have[w.Name]
		if !ok {
			out = append(out, fmt.Sprintf("%s.%s: missing", where, w.Name))
			continue
		}
		if msg := cmp(w, g); msg != "" {
			out = append(out, fmt.Sprintf("%s.%s: %s", where, w.Name, msg))
		}
	}
	return out
}

// sameFilterField compares the parts of a filter field a derived filter copies.
func sameFilterField(w, g shape) string {
	switch {
	case w.Type != g.Type:
		return fmt.Sprintf("type %s, but %s in the base filter", g.Type, w.Type)
	case w.Default != g.Default:
		return fmt.Sprintf("default %q, but %q in the base filter", g.Default, w.Default)
	case w.Tag != g.Tag:
		return fmt.Sprintf("%s tag %q, but %q in the base filter", tagKey, g.Tag, w.Tag)
	}
	return ""
}

// sameRestField compares a GraphQL field with the REST property of the same name.
func sameRestField(w, g shape) string {
	switch {
	case w.Type != g.Type:
		return fmt.Sprintf("type %s in GraphQL, %s in REST", w.Type, g.Type)
	case w.Required != g.Required:
		return fmt.Sprintf("required %t in GraphQL, %t in REST", w.Required, g.Required)
	}
	return ""
}

// derivedBase returns the base filter name of `Admin<X>Filter` or `Scoped<X>Filter`.
func derivedBase(name string) (string, bool) {
	for _, pfx := range []string{"Admin", "Scoped"} {
		base, ok := strings.CutPrefix(name, pfx)
		if ok && len(base) > len(suffixFilter) && strings.HasSuffix(base, suffixFilter) {
			return base, true
		}
	}
	return "", false
}

func isOperator(name string) bool {
	return name == "AND" || name == "OR" || name == "NOT"
}

// filterProblems checks the filter types of one schema language against the filter rules:
//   - `<X>Filter` holds no `AND`, `OR`, `NOT` and no field of a `<Y>RelationFilter`.
//   - `Admin<X>Filter` and `Scoped<X>Filter` hold the fields of `<X>Filter` (GraphQL: the
//     same name, type, default and tag; REST: the `allOf` reference) and, besides them,
//     `AND`, `OR`, `NOT` of their own type and fields of a `<Y>RelationFilter`.
//   - `<Y>RelationFilter` has `some`, `every`, `none` of `<Y>Filter` and `exists`.
//   - A field of `<X>Filter` that is a list of an enum is a problem: the field takes the
//     `<Enum>EnumFilter` (`equals`, `in`, `notEquals`, `notIn`).
func filterProblems(lang string, types map[string]*shapeType) []string {
	var out []string
	filterKind := kindInput
	if lang == "openapi" {
		filterKind = kindObject
	}
	for _, name := range sortedKeys(types) {
		t := types[name]
		if t.Kind != filterKind || !strings.HasSuffix(name, suffixFilter) {
			continue
		}
		switch base, derived := derivedBase(name); {
		case strings.HasSuffix(name, suffixRelation):
			out = append(out, relationProblems(lang, name, t)...)
		case derived:
			out = append(out, derivedProblems(lang, name, base, types)...)
		default:
			out = append(out, baseProblems(lang, name, t)...)
			out = append(out, enumListProblems(lang, name, t, types)...)
		}
	}
	return out
}

func baseProblems(lang, name string, t *shapeType) []string {
	var out []string
	for _, f := range t.Fields {
		if isOperator(f.Name) || strings.HasSuffix(strings.Trim(f.Type, "[]"), suffixRelation) {
			out = append(out, fmt.Sprintf("%s: %s.%s: a %s holds no AND, OR, NOT or relation filter field: they belong to the Admin and Scoped filters", lang, name, f.Name, suffixFilter))
		}
	}
	return out
}

// enumListProblems reports a field that is a list of an enum. The fields of an
// `<Enum>EnumFilter` are the operators of the filter and are not checked.
func enumListProblems(lang, name string, t *shapeType, types map[string]*shapeType) []string {
	if strings.HasSuffix(name, suffixEnum) {
		return nil
	}
	var out []string
	for _, f := range t.Fields {
		inner, list := strings.CutPrefix(f.Type, "[")
		if !list {
			continue
		}
		if e := types[strings.TrimSuffix(inner, "]")]; e != nil && e.Kind == kindEnum {
			out = append(out, fmt.Sprintf("%s: %s.%s: a list of the enum %s is not a filter: take the %s%s (equals, in, notEquals, notIn)", lang, name, f.Name, strings.TrimSuffix(inner, "]"), strings.TrimSuffix(inner, "]"), suffixEnum))
		}
	}
	return out
}

func relationProblems(lang, name string, t *shapeType) []string {
	target := strings.TrimSuffix(name, suffixRelation) + suffixFilter
	var out []string
	for _, f := range t.Fields {
		switch {
		case f.Name == "exists" && f.Type == "Boolean":
		case slices.Contains([]string{"some", "every", "none"}, f.Name) && f.Type == target:
		default:
			out = append(out, fmt.Sprintf("%s: %s.%s: a relation filter has some, every, none of %s and exists of Boolean only (found %s)", lang, name, f.Name, target, f.Type))
		}
	}
	return out
}

func derivedProblems(lang, name, base string, types map[string]*shapeType) []string {
	b, t := types[base], types[name]
	if b == nil {
		return []string{fmt.Sprintf("%s: %s has no %s to take the fields from", lang, name, base)}
	}
	var out []string
	own := t.Fields
	if lang == "openapi" {
		if !slices.Contains(t.Parents, base) {
			out = append(out, fmt.Sprintf("%s: %s needs an allOf member $ref %s", lang, name, base))
		}
	} else {
		out = append(out, fieldDiffs(lang+": "+name, b.Fields, t.Fields, sameFilterField)...)
		own = nil
		inBase := map[string]bool{}
		for _, f := range b.Fields {
			inBase[f.Name] = true
		}
		for _, f := range t.Fields {
			if !inBase[f.Name] {
				own = append(own, f)
			}
		}
	}
	for _, f := range own {
		operator := isOperator(f.Name) && f.Type == "["+name+"]"
		relation := strings.HasSuffix(f.Type, suffixRelation) && !strings.Contains(f.Type, "[")
		if !operator && !relation {
			out = append(out, fmt.Sprintf("%s: %s.%s: only the fields of %s, AND, OR, NOT of %s and a field of a %s are allowed (found %s)", lang, name, f.Name, base, name, suffixRelation, f.Type))
		}
	}
	return out
}

// nestedFilterProblems reports an argument of a field of a type other than a root type that
// takes an `Admin<X>Filter` or `Scoped<X>Filter` of the types in the shapes: a list under
// another entity takes `<X>Filter`.
func nestedFilterProblems(doc *ast.SchemaDocument, types map[string]*shapeType) []string {
	roots := gqlRoots(doc)
	var out []string
	for _, d := range doc.Definitions {
		if roots[d.Name] || (d.Kind != ast.Object && d.Kind != ast.Interface) {
			continue
		}
		for _, f := range d.Fields {
			for _, a := range f.Arguments {
				base, derived := derivedBase(a.Type.NamedType)
				if _, own := types[a.Type.NamedType]; derived && own {
					out = append(out, fmt.Sprintf("graphql: %s.%s(%s): a list under another entity takes %s, not %s", d.Name, f.Name, a.Name, base, a.Type.NamedType))
				}
			}
		}
	}
	return out
}

// pairProblems compares each GraphQL type with the REST schema of the same name: the kind,
// the fields (REST names, types, required) and the enum values. The GraphQL `entityId` is
// the REST `id`, and the `id` of a Node and a `purgedId` have no REST field.
func pairProblems(gql, rest map[string]*shapeType) []string {
	var out []string
	for _, name := range sortedKeys(gql) {
		g, r := gql[name], rest[name]
		if r == nil {
			continue
		}
		if (g.Kind == kindEnum) != (r.Kind == kindEnum) {
			out = append(out, fmt.Sprintf("%s: GraphQL has %s %s, REST has %s", name, g.Kind, name, r.Kind))
			continue
		}
		if g.Kind == kindEnum {
			if !slices.Equal(sortedCopy(g.Values), sortedCopy(r.Values)) {
				out = append(out, fmt.Sprintf("%s: enum values %s in GraphQL (lower case), %s in REST", name, strings.Join(sortedCopy(g.Values), ","), strings.Join(sortedCopy(r.Values), ",")))
			}
			continue
		}
		var want []shape
		for _, f := range g.Fields {
			if g.Node && f.Name == "id" || f.Name == purgedID {
				continue
			}
			f.Name = restName(f.Name)
			want = append(want, f)
		}
		got := flatFields(rest, name, map[string]bool{})
		out = append(out, fieldDiffs(name, want, got, sameRestField)...)
		have := map[string]bool{}
		for _, f := range want {
			have[f.Name] = true
		}
		for _, f := range got {
			if !have[f.Name] {
				out = append(out, fmt.Sprintf("%s.%s: REST only, GraphQL has no field for it", name, f.Name))
			}
		}
	}
	return out
}

func sortedCopy(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// shapeCheck applies the filter rules to the new sources, to the legacy arguments that take
// their filters, and compares the GraphQL and REST types of the new sources. The legacy
// types themselves are not checked.
func shapeCheck(root string) ([]string, error) {
	own, err := mergeOptional(filepath.Join(root, gqlNewDir))
	if err != nil || own.Doc == nil {
		return nil, err
	}
	merged, err := gqlMerge(filepath.Join(root, gqlNewDir), filepath.Join(root, gqlDir))
	if err != nil {
		return nil, err
	}
	gql := gqlShapes(own.Doc)
	out := filterProblems("graphql", gql)
	out = append(out, nestedFilterProblems(merged.Doc, gql)...)
	out = append(out, adminGQLProblems(own.Doc)...)
	if files, _ := filepath.Glob(filepath.Join(root, restNewDir, "*.yaml")); len(files) == 0 {
		return out, nil
	}
	restDoc, err := restMerge(filepath.Join(root, restNewDir))
	if err != nil {
		return nil, err
	}
	comps, _ := restDoc.Doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	paths, _ := restDoc.Doc["paths"].(object)
	out = append(out, adminRESTProblems(paths)...)
	rest := restShapes(schemas)
	out = append(out, filterProblems("openapi", rest)...)
	for _, p := range pairProblems(gql, rest) {
		out = append(out, "schema: "+p)
	}
	return out, nil
}
