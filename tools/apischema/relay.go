package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/vektah/gqlparser/v2/ast"
)

// gqlGrapheneSchema is the part of the WebUI schema that the v2 files do not
// carry: the types served by the graphene subgraph. It is not split.
const gqlGrapheneSchema = "api/legacy/graphql/schema.graphql"

// isFederationDirective reports a federation directive. relay-compiler does
// not know them, so the relay schema leaves them out.
func isFederationDirective(name string) bool {
	switch name {
	case "link", "key", "shareable", "override", "external", "requires", "provides", "extends", "inaccessible", "tag":
		return true
	}
	return false
}

// isServerDirective reports a directive only the server reads (gqlgen code
// generation): the directives gqlgen defines for the schema (`config.DirGo*`
// of gqlgen, and `goEmbedInterface` of its modelgen plugin). Clients do not
// need it, so the relay schema and the merged schema leave it out.
func isServerDirective(name string) bool {
	switch name {
	case config.DirGoModel, config.DirGoExtraField, config.DirGoField, config.DirGoTag, config.DirGoEnum, "goEmbedInterface":
		return true
	}
	return false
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
		if !isFederationDirective(d.Name) && !isServerDirective(d.Name) {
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

// mergeOptional merges the files of a directory, or returns nil when it has none.
func mergeOptional(dir string) (mergeResult[*ast.SchemaDocument], error) {
	files, err := filepath.Glob(filepath.Join(dir, "*"+gqlExt))
	if err != nil || len(files) == 0 {
		return mergeResult[*ast.SchemaDocument]{}, err
	}
	return gqlMerge(dir)
}

// composeRelay builds the schema the WebUI queries run against from three
// layers, highest first: the new schema (`api/graphql`), the legacy v2 split
// files, and the graphene part of the legacy schema. A type a higher layer
// defines replaces the lower layers' definition whole. The fields of the
// operation types are combined, and a field a higher layer defines wins.
// Federation names and directives, and the server-only directives, are left out.
func composeRelay(root string) (*ast.SchemaDocument, error) {
	data, err := os.ReadFile(filepath.Join(root, gqlGrapheneSchema))
	if err != nil {
		return nil, err
	}
	graphene, err := parseGQL(gqlGrapheneSchema, data)
	if err != nil {
		return nil, err
	}
	var layers []*ast.SchemaDocument
	for _, dir := range []string{gqlNewDir, gqlDir} {
		res, err := mergeOptional(filepath.Join(root, dir))
		if err != nil {
			return nil, err
		}
		doc, problems := res.Doc, res.Problems
		if len(problems) > 0 {
			return nil, fmt.Errorf("the schema in %s has problems; run apischema check\n%s", dir, strings.Join(problems, "\n"))
		}
		if doc != nil {
			layers = append(layers, doc)
		}
	}
	layers = append(layers, graphene)

	roots := map[string]bool{}
	for _, l := range layers {
		for r := range gqlRoots(l) {
			roots[r] = true
		}
	}
	out := &ast.SchemaDocument{}
	index := map[string]*ast.Definition{}
	definedAt := map[string]int{}
	// The operation types take the fields of every layer, highest layer first.
	for _, l := range layers {
		for _, d := range append(append(ast.DefinitionList{}, l.Definitions...), l.Extensions...) {
			if !roots[d.Name] {
				continue
			}
			cp := cleanDefinition(d)
			if prev, ok := index[cp.Name]; ok {
				mergeExtension(prev, cp)
				continue
			}
			index[cp.Name] = cp
			out.Definitions = append(out.Definitions, cp)
		}
	}
	for i, l := range layers {
		for _, d := range l.Definitions {
			if roots[d.Name] || isFederationName(d.Name) || index[d.Name] != nil {
				continue
			}
			cp := cleanDefinition(d)
			index[cp.Name] = cp
			definedAt[cp.Name] = i
			out.Definitions = append(out.Definitions, cp)
		}
	}
	for i, l := range layers {
		for _, e := range l.Extensions {
			if roots[e.Name] || isFederationName(e.Name) {
				continue
			}
			target, ok := index[e.Name]
			if !ok {
				return nil, fmt.Errorf("type %s is extended but no file defines it", e.Name)
			}
			if definedAt[e.Name] >= i {
				mergeExtension(target, cleanDefinition(e))
			}
		}
	}
	seen := map[string]bool{}
	for _, l := range layers {
		for _, d := range l.Directives {
			if isFederationDirective(d.Name) || isServerDirective(d.Name) || seen[d.Name] {
				continue
			}
			seen[d.Name] = true
			out.Directives = append(out.Directives, d)
		}
	}
	sd := &ast.SchemaDefinition{}
	for _, kind := range []string{"query", "mutation", "subscription"} {
		name := gqlRootNames()[kind]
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
