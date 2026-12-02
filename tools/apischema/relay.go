package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// gqlGrapheneSchema is the part of the WebUI schema that the v2 files do not
// carry: the types served by the graphene subgraph. It is not split.
const gqlGrapheneSchema = "api/legacy/graphql/schema.graphql"

// federationDirectiveNames are the federation directives. relay-compiler does
// not know them, so the relay schema leaves them out.
var federationDirectiveNames = map[string]bool{
	"link": true, "key": true, "shareable": true, "override": true, "external": true,
	"requires": true, "provides": true, "extends": true, "inaccessible": true, "tag": true,
}

// isFederationName reports a type or field that only federation uses.
func isFederationName(name string) bool {
	switch name {
	case "_Entity", "_Service", "_Any", "_entities", "_service", "link__Import", "link__Purpose", "federation__FieldSet":
		return true
	}
	return strings.HasPrefix(name, "federation__") || strings.HasPrefix(name, "link__")
}

func stripDirectives(list ast.DirectiveList) ast.DirectiveList {
	var out ast.DirectiveList
	for _, d := range list {
		if !federationDirectiveNames[d.Name] {
			out = append(out, d)
		}
	}
	return out
}

func cleanDefinition(d *ast.Definition) *ast.Definition {
	cp := *d
	cp.Directives = stripDirectives(d.Directives)
	cp.Fields = nil
	for _, f := range d.Fields {
		if isFederationName(f.Name) {
			continue
		}
		fc := *f
		fc.Directives = stripDirectives(f.Directives)
		fc.Arguments = nil
		for _, a := range f.Arguments {
			ac := *a
			ac.Directives = stripDirectives(a.Directives)
			fc.Arguments = append(fc.Arguments, &ac)
		}
		cp.Fields = append(cp.Fields, &fc)
	}
	cp.EnumValues = nil
	for _, v := range d.EnumValues {
		vc := *v
		vc.Directives = stripDirectives(v.Directives)
		cp.EnumValues = append(cp.EnumValues, &vc)
	}
	return &cp
}

// composeRelay builds the schema the WebUI queries run against: the graphene
// part of the legacy schema plus the merged v2 schema. The v2 side adds its
// types and the fields of the operation types; a type both sides define keeps
// the graphene definition. Federation names and directives are left out.
func composeRelay(root string) (*ast.SchemaDocument, error) {
	data, err := os.ReadFile(filepath.Join(root, gqlGrapheneSchema))
	if err != nil {
		return nil, err
	}
	base, err := parseGQL(gqlGrapheneSchema, data)
	if err != nil {
		return nil, err
	}
	v2, problems, err := gqlMerge(filepath.Join(root, gqlNewDir), filepath.Join(root, gqlDir))
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the merged schema has problems; run apischema check\n%s", strings.Join(problems, "\n"))
	}
	dropEmptyRoots(v2)
	roots := gqlRoots(v2)
	for r := range gqlRoots(base) {
		roots[r] = true
	}

	out := &ast.SchemaDocument{}
	index := map[string]*ast.Definition{}
	add := func(d *ast.Definition) {
		if isFederationName(d.Name) {
			return
		}
		cp := cleanDefinition(d)
		index[cp.Name] = cp
		out.Definitions = append(out.Definitions, cp)
	}
	for _, d := range base.Definitions {
		add(d)
	}
	for _, d := range v2.Definitions {
		prev, dup := index[d.Name]
		switch {
		case !dup:
			add(d)
		case roots[d.Name]:
			mergeExtension(prev, cleanDefinition(d))
		}
	}
	for _, e := range append(append(ast.DefinitionList{}, base.Extensions...), v2.Extensions...) {
		if isFederationName(e.Name) {
			continue
		}
		cp := cleanDefinition(e)
		if target, ok := index[cp.Name]; ok {
			mergeExtension(target, cp)
			continue
		}
		return nil, fmt.Errorf("type %s is extended but no file defines it", cp.Name)
	}
	seen := map[string]bool{}
	for _, d := range append(append(ast.DirectiveDefinitionList{}, base.Directives...), v2.Directives...) {
		if federationDirectiveNames[d.Name] || seen[d.Name] {
			continue
		}
		seen[d.Name] = true
		out.Directives = append(out.Directives, d)
	}
	sd := &ast.SchemaDefinition{}
	for _, kind := range []string{"query", "mutation", "subscription"} {
		name := gqlRootNames[kind]
		if d, ok := index[name]; ok && len(d.Fields) > 0 {
			sd.OperationTypes = append(sd.OperationTypes, &ast.OperationTypeDefinition{Operation: ast.Operation(kind), Type: name})
		}
	}
	out.Schema = ast.SchemaDefinitionList{sd}
	return out, nil
}

// relaySchema writes the composed schema to path.
func relaySchema(root, path string) error {
	doc, err := composeRelay(root)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(formatGQL(doc)), 0o644)
}

// mergeExtension adds what ext has and target lacks: fields, interfaces,
// enum values and union members.
func mergeExtension(target, ext *ast.Definition) {
	has := map[string]bool{}
	for _, f := range target.Fields {
		has[f.Name] = true
	}
	for _, f := range ext.Fields {
		if !has[f.Name] {
			target.Fields = append(target.Fields, f)
		}
	}
	has = map[string]bool{}
	for _, i := range target.Interfaces {
		has[i] = true
	}
	for _, i := range ext.Interfaces {
		if !has[i] {
			target.Interfaces = append(target.Interfaces, i)
		}
	}
	has = map[string]bool{}
	for _, v := range target.EnumValues {
		has[v.Name] = true
	}
	for _, v := range ext.EnumValues {
		if !has[v.Name] {
			target.EnumValues = append(target.EnumValues, v)
		}
	}
	has = map[string]bool{}
	for _, t := range target.Types {
		has[t] = true
	}
	for _, t := range ext.Types {
		if !has[t] {
			target.Types = append(target.Types, t)
		}
	}
}
