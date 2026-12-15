package main

import (
	"fmt"
	"path/filepath"

	"github.com/vektah/gqlparser/v2/ast"
)

// listArgCheck checks the list arguments of the new GraphQL sources against the REST schemas.
func listArgCheck(root string) ([]string, error) {
	g, err := mergeOptional(filepath.Join(root, gqlNewDir))
	if err != nil || g.Doc == nil {
		return nil, err
	}
	rest := object{}
	if files, _ := filepath.Glob(filepath.Join(root, restNewDir, "*.yaml")); len(files) > 0 {
		r, err := restMerge(filepath.Join(root, restNewDir))
		if err != nil {
			return nil, err
		}
		rest = r.Doc
	}
	return listArgProblems(g.Doc, rest), nil
}

// listArgProblems reports a field argument that is a list and has no `min` in its
// `@goTag(key: "validate")`: the argument of a list is checked by that tag, so an empty list
// is accepted without it. A REST property that is a list of the same element type must state the
// same item bounds as the tag.
func listArgProblems(doc *ast.SchemaDocument, rest object) []string {
	comps, _ := rest["components"].(object)
	schemas, _ := comps["schemas"].(object)
	var out []string
	for _, list := range []ast.DefinitionList{doc.Definitions, doc.Extensions} {
		for _, d := range list {
			if d.Kind != ast.Object {
				continue
			}
			for _, f := range d.Fields {
				for _, a := range f.Arguments {
					if a.Type.Elem == nil {
						continue
					}
					where := fmt.Sprintf("%s.%s(%s)", d.Name, f.Name, a.Name)
					tag, _ := directiveValidateTag(a.Directives)
					t := parseTag(tag)
					if !t.lo.set {
						out = append(out, fmt.Sprintf("graphql: %s: a list argument needs `min` in @goTag(key: %q), or an empty list is accepted", where, tagKey))
					}
					out = append(out, restListBoundProblems(schemas, where, a.Type.Elem.NamedType, t)...)
				}
			}
		}
	}
	return out
}

// restListBoundProblems compares the tag of a list argument with each REST property that is a
// list of the same element type.
func restListBoundProblems(schemas object, where, elem string, t tagRange) []string {
	var out []string
	for _, sn := range sortedKeys(schemas) {
		s, _ := schemas[sn].(object)
		props := inlineProps(s)
		for _, pn := range sortedKeys(props) {
			p, _ := props[pn].(object)
			items, _ := p["items"].(object)
			if p["type"] != "array" || items["$ref"] != schemaRefPfx+elem {
				continue
			}
			bounds := func(key string) bound {
				v, set := p[key]
				return bound{fmt.Sprint(v), set}
			}
			at := fmt.Sprintf("%s and %s.%s", where, sn, pn)
			for _, m := range []string{
				compareBound(boundLabel{at, "minItems", "min"}, bounds("minItems"), t.lo),
				compareBound(boundLabel{at, "maxItems", "max"}, bounds("maxItems"), t.hi),
			} {
				if m != "" {
					out = append(out, m)
				}
			}
		}
	}
	return out
}
