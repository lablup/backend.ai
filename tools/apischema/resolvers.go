package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"go.yaml.in/yaml/v3"
)

// gqlgenConfig is the path of the gqlgen config under the repository root.
const gqlgenConfig = "internal/api/graphql/gqlgen.yml"

// gqlgenModels is the `models` map of gqlgen.yml.
type gqlgenModels struct {
	Models map[string]struct {
		Fields map[string]struct {
			Resolver bool `yaml:"resolver"`
		} `yaml:"fields"`
	} `yaml:"models"`
}

// needsResolver reports a field of an object type that gqlgen binds to a struct field the
// generated model does not fill: a field with arguments (a list under a parent), a to-one
// reference to an entity and a Page or Connection. Registered as `resolver: true`, gqlgen
// writes a resolver method for it, so an unimplemented field answers not-implemented and the
// object that holds it still resolves.
func needsResolver(doc *ast.SchemaDocument, d *ast.Definition, f *ast.FieldDefinition) bool {
	if d.Kind != ast.Object {
		return false
	}
	for _, sfx := range []string{"Payload", "Edge", suffixPage, suffixConnection} {
		if strings.HasSuffix(d.Name, sfx) {
			return false
		}
	}
	if len(f.Arguments) > 0 {
		return true
	}
	t := doc.Definitions.ForName(f.Type.Name())
	if t == nil || t.Kind == ast.Enum || t.Kind == ast.Scalar {
		return false
	}
	return t.Name == "Node" || slices.Contains(t.Interfaces, "Node") ||
		strings.HasSuffix(t.Name, suffixPage) || strings.HasSuffix(t.Name, suffixConnection)
}

// resolverProblems reports the fields that need a resolver and have no `resolver: true` in
// gqlgen.yml. A root type is not checked: gqlgen writes a resolver for each of its fields.
func resolverProblems(root string, doc *ast.SchemaDocument) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, gqlgenConfig))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg gqlgenModels
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	roots := gqlRoots(doc)
	var out []string
	for _, d := range doc.Definitions {
		if roots[d.Name] {
			continue
		}
		for _, f := range d.Fields {
			if needsResolver(doc, d, f) && !cfg.Models[d.Name].Fields[f.Name].Resolver {
				out = append(out, fmt.Sprintf("graphql: %s.%s: register it in %s as `models: %s: fields: %s: resolver: true`, or gqlgen leaves it nil and the parent answers a non-null error", d.Name, f.Name, gqlgenConfig, d.Name, f.Name))
			}
		}
	}
	return out, nil
}
