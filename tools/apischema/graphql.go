package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

const (
	gqlSnapshot = "api/legacy/graphql/v2-schema.graphql"
	gqlDir      = "api/legacy/graphql/v2"
	gqlNewDir   = "api/graphql"
	gqlExt      = ".graphqls"
)

// gqlRootNames are the operation types when the schema definition names none.
func gqlRootNames() map[string]string {
	return map[string]string{"query": "Query", "mutation": "Mutation", "subscription": "Subscription"}
}

func parseGQL(name string, data []byte) (*ast.SchemaDocument, error) {
	doc, err := parser.ParseSchema(&ast.Source{Name: name, Input: string(data)})
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	return doc, nil
}

func formatGQL(doc *ast.SchemaDocument) string {
	var buf bytes.Buffer
	formatter.NewFormatter(&buf, formatter.WithIndent("  ")).FormatSchemaDocument(doc)
	return buf.String()
}

// formatFile formats a document with a blank line between the elements.
func formatFile(doc *ast.SchemaDocument) string {
	var parts []string
	one := func(d *ast.SchemaDocument) { parts = append(parts, formatGQL(d)) }
	for _, sd := range doc.Schema {
		one(&ast.SchemaDocument{Schema: ast.SchemaDefinitionList{sd}})
	}
	for _, sd := range doc.SchemaExtension {
		one(&ast.SchemaDocument{SchemaExtension: ast.SchemaDefinitionList{sd}})
	}
	for _, d := range doc.Directives {
		one(&ast.SchemaDocument{Directives: ast.DirectiveDefinitionList{d}})
	}
	for _, d := range doc.Definitions {
		one(&ast.SchemaDocument{Definitions: ast.DefinitionList{d}})
	}
	for _, d := range doc.Extensions {
		one(&ast.SchemaDocument{Extensions: ast.DefinitionList{d}})
	}
	for _, d := range doc.DirectiveExtensions {
		one(&ast.SchemaDocument{DirectiveExtensions: ast.DirectiveDefinitionList{d}})
	}
	return strings.Join(parts, "\n")
}

// gqlRoots returns the operation type names of the schema definition.
func gqlRoots(doc *ast.SchemaDocument) map[string]bool {
	roots := map[string]bool{}
	add := func(list ast.SchemaDefinitionList) {
		for _, sd := range list {
			for _, op := range sd.OperationTypes {
				roots[op.Type] = true
			}
		}
	}
	add(doc.Schema)
	add(doc.SchemaExtension)
	if len(roots) == 0 {
		for _, n := range gqlRootNames() {
			roots[n] = true
		}
	}
	return roots
}

// special reports a name that always lives in the common file: federation
// machinery (`_Entity`, `join__Graph`).
func special(name string) bool {
	return strings.HasPrefix(name, "_") || strings.Contains(name, "__")
}

// mergeResult is a merged document and the problems found while merging.
type mergeResult[D any] struct {
	Doc      D
	Problems []string
}

// gqlMerge reads the files of the directories into one document and reports
// the types that two files both define. A directory may be absent.
func gqlMerge(dirs ...string) (mergeResult[*ast.SchemaDocument], error) {
	var paths []string
	for _, dir := range dirs {
		p, err := filepath.Glob(filepath.Join(dir, "*"+gqlExt))
		if err != nil {
			return mergeResult[*ast.SchemaDocument]{}, err
		}
		sort.Strings(p)
		paths = append(paths, p...)
	}
	if len(paths) == 0 {
		return mergeResult[*ast.SchemaDocument]{}, fmt.Errorf("no %s file in %s", gqlExt, strings.Join(dirs, ", "))
	}
	docs := make([]*ast.SchemaDocument, len(paths))
	labels := make([]string, len(paths))
	all := &ast.SchemaDocument{}
	for i, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return mergeResult[*ast.SchemaDocument]{}, err
		}
		labels[i] = filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p))
		if docs[i], err = parseGQL(labels[i], data); err != nil {
			return mergeResult[*ast.SchemaDocument]{}, err
		}
		all.Schema = append(all.Schema, docs[i].Schema...)
		all.SchemaExtension = append(all.SchemaExtension, docs[i].SchemaExtension...)
	}
	roots := gqlRoots(all)

	merged := &ast.SchemaDocument{}
	var problems []string
	defined := map[string]*ast.Definition{}
	definedIn := map[string]string{}
	directives := map[string]string{}
	for i, doc := range docs {
		label := labels[i]
		for _, d := range doc.Definitions {
			prev, dup := defined[d.Name]
			switch {
			case !dup:
				cp := *d
				defined[d.Name] = &cp
				definedIn[d.Name] = label
				merged.Definitions = append(merged.Definitions, &cp)
			case roots[d.Name]:
				have := map[string]bool{}
				for _, f := range prev.Fields {
					have[f.Name] = true
				}
				for _, f := range d.Fields {
					if have[f.Name] {
						problems = append(problems, fmt.Sprintf("graphql: field %s.%s is defined in %s and %s", d.Name, f.Name, definedIn[d.Name], label))
						continue
					}
					prev.Fields = append(prev.Fields, f)
				}
			case d.Kind == ast.Scalar && prev.Kind == ast.Scalar && sameText(&ast.SchemaDocument{Definitions: ast.DefinitionList{prev}}, &ast.SchemaDocument{Definitions: ast.DefinitionList{d}}):
			default:
				problems = append(problems, fmt.Sprintf("graphql: type %s is defined in %s and %s", d.Name, definedIn[d.Name], label))
			}
		}
		for _, d := range doc.Directives {
			text := formatGQL(&ast.SchemaDocument{Directives: ast.DirectiveDefinitionList{d}})
			if prev, dup := directives[d.Name]; dup {
				if prev != text {
					problems = append(problems, fmt.Sprintf("graphql: directive @%s is defined differently in %s", d.Name, label))
				}
				continue
			}
			directives[d.Name] = text
			merged.Directives = append(merged.Directives, d)
		}
		merged.Schema = append(merged.Schema, doc.Schema...)
		merged.SchemaExtension = append(merged.SchemaExtension, doc.SchemaExtension...)
		merged.DirectiveExtensions = append(merged.DirectiveExtensions, doc.DirectiveExtensions...)
		merged.Extensions = append(merged.Extensions, doc.Extensions...)
	}
	return mergeResult[*ast.SchemaDocument]{Doc: merged, Problems: problems}, nil
}

func sameText(a, b *ast.SchemaDocument) bool {
	return formatGQL(a) == formatGQL(b)
}

// dropEmptyRoots removes the root types that have no field in the merged
// schema, from the definitions and from the `schema` definition.
func dropEmptyRoots(doc *ast.SchemaDocument) {
	roots := gqlRoots(doc)
	fields := map[string]int{}
	for _, d := range doc.Definitions {
		fields[d.Name] += len(d.Fields)
	}
	for _, d := range doc.Extensions {
		fields[d.Name] += len(d.Fields)
	}
	empty := map[string]bool{}
	for n := range roots {
		if fields[n] == 0 {
			empty[n] = true
		}
	}
	if len(empty) == 0 {
		return
	}
	keep := func(list ast.DefinitionList) ast.DefinitionList {
		var out ast.DefinitionList
		for _, d := range list {
			if !empty[d.Name] {
				out = append(out, d)
			}
		}
		return out
	}
	doc.Definitions = keep(doc.Definitions)
	doc.Extensions = keep(doc.Extensions)
	prune := func(list ast.SchemaDefinitionList) {
		for _, sd := range list {
			var ops ast.OperationTypeDefinitionList
			for _, op := range sd.OperationTypes {
				if !empty[op.Type] {
					ops = append(ops, op)
				}
			}
			sd.OperationTypes = ops
		}
	}
	prune(doc.Schema)
	prune(doc.SchemaExtension)
}

// federationDirectives are declared by the gateway, not by the schema files.
const federationDirectives = `
directive @link(url: String, as: String, for: String, import: [String]) repeatable on SCHEMA
directive @key(fields: String!, resolvable: Boolean) repeatable on OBJECT | INTERFACE
directive @shareable repeatable on OBJECT | FIELD_DEFINITION
directive @override(from: String!, label: String) on FIELD_DEFINITION
directive @external on OBJECT | FIELD_DEFINITION
directive @requires(fields: String!) on FIELD_DEFINITION
directive @provides(fields: String!) on FIELD_DEFINITION
directive @extends on OBJECT | INTERFACE
directive @inaccessible on FIELD_DEFINITION | OBJECT | INTERFACE | UNION | ARGUMENT_DEFINITION | SCALAR | ENUM | ENUM_VALUE | INPUT_OBJECT | INPUT_FIELD_DEFINITION
directive @tag(name: String!) repeatable on FIELD_DEFINITION | OBJECT | INTERFACE | UNION | ARGUMENT_DEFINITION | SCALAR | ENUM | ENUM_VALUE | INPUT_OBJECT | INPUT_FIELD_DEFINITION
`

// validateGQL validates the merged schema: every type and directive
// resolves, and no name is defined twice. A federation stub (`extend type X`
// of a type no file defines) counts as the definition of X.
func validateGQL(doc *ast.SchemaDocument) error {
	prelude, err := parser.ParseSchema(validator.Prelude)
	if err != nil {
		return err
	}
	fed, err := parser.ParseSchema(&ast.Source{Name: "federation", Input: federationDirectives})
	if err != nil {
		return err
	}
	v := &ast.SchemaDocument{
		Schema:          doc.Schema,
		SchemaExtension: doc.SchemaExtension,
		Definitions:     append(append(ast.DefinitionList{}, prelude.Definitions...), doc.Definitions...),
		Directives:      append(ast.DirectiveDefinitionList{}, prelude.Directives...),
	}
	declared := map[string]bool{}
	for _, d := range doc.Directives {
		declared[d.Name] = true
	}
	for _, d := range prelude.Directives {
		declared[d.Name] = true
	}
	v.Directives = append(v.Directives, doc.Directives...)
	for _, d := range fed.Directives {
		if !declared[d.Name] {
			v.Directives = append(v.Directives, d)
		}
	}
	defined := map[string]bool{}
	for _, d := range v.Definitions {
		defined[d.Name] = true
	}
	for _, e := range doc.Extensions {
		if defined[e.Name] {
			v.Extensions = append(v.Extensions, e)
			continue
		}
		defined[e.Name] = true
		v.Definitions = append(v.Definitions, e)
	}
	_, verr := validator.ValidateSchemaDocument(v)
	if verr == nil {
		return nil
	}
	return verr
}

// gqlCheck validates the schema merged from the new sources and the legacy files.
func gqlCheck(root string) ([]string, error) {
	res, err := gqlMerge(filepath.Join(root, gqlNewDir), filepath.Join(root, gqlDir))
	if err != nil {
		return nil, err
	}
	merged, problems := res.Doc, res.Problems
	dropEmptyRoots(merged)
	if err := validateGQL(merged); err != nil {
		problems = append(problems, "graphql: "+strings.ReplaceAll(err.Error(), "\n", "\ngraphql: "))
	}
	own, err := mergeOptional(filepath.Join(root, gqlNewDir))
	if err != nil || own.Doc == nil {
		return problems, err
	}
	return append(problems, gqlInputTagProblems(own.Doc)...), nil
}
