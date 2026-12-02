package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
)

const bundleOpenAPI = "3.0.3"

// restBundle writes the OpenAPI document of one tag for code generation: the paths
// and schemas of <src>/<tag>.yaml and the shared schemas it reaches from
// <src>/components and, when src is not api/openapi, from api/openapi/components.
// oapi-codegen resolves `$ref` inside one document, so the shared schemas are copied in.
func restBundle(root, src, tag, out string) error {
	doc, err := readYAML(filepath.Join(src, tag+".yaml"))
	if err != nil {
		return err
	}
	paths, _ := doc["paths"].(object)
	if len(paths) == 0 {
		return fmt.Errorf("%s.yaml has no paths", tag)
	}
	own := object{}
	if c, ok := doc["components"].(object); ok {
		if s, ok := c["schemas"].(object); ok {
			own = s
		}
	}
	schemas := object{}
	for n, v := range own {
		schemas[n] = v
	}
	dirs := []string{filepath.Join(src, restComponents)}
	if shared := filepath.Join(root, restNewDir, restComponents); shared != dirs[0] {
		dirs = append(dirs, shared)
	}
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
		if err != nil {
			return err
		}
		sort.Strings(files)
		for _, f := range files {
			comp, err := readYAML(f)
			if err != nil {
				return err
			}
			for n, v := range comp {
				if prev, dup := schemas[n]; dup && !reflect.DeepEqual(prev, v) {
					return fmt.Errorf("schema %s is defined differently in %s and elsewhere", n, f)
				}
				schemas[n] = v
			}
		}
	}
	seeds := map[string]bool{}
	if err := schemaRefs(paths, seeds); err != nil {
		return fmt.Errorf("paths: %w", err)
	}
	for n := range own {
		seeds[n] = true
	}
	keep, err := schemaClosure(schemas, seeds)
	if err != nil {
		return err
	}
	used := object{}
	for n := range keep {
		used[n] = schemas[n]
	}
	return writeYAML(out, object{
		"openapi":    bundleOpenAPI,
		"info":       object{"title": tag, "version": "0"},
		"paths":      paths,
		"components": object{"schemas": used},
	})
}
