// Command figure draws the figures of the architecture guide from their data files.
//
// Usage, from the repository root:
//
//	go run ./tools/figure [--root <dir>] [--dir <dir of the data files>]
//
// It reads every `<name>.yaml` of the directory and writes `<name>.svg` (English) and
// `<name>.ko.svg` (Korean) next to it. The names the data takes from the GraphQL schema
// (`api/schema.graphql`) are checked first; with a problem nothing is written and every problem
// is printed. `go generate ./...` runs it, so CI fails on a figure that is behind its data, and
// on a box whose tables the migrations do not have.
//
// It also draws the data files of the code structure in the `code` directory of the data files
// (code.go; `tools/internal/codemap` reads them).
//
//	go run ./tools/figure structure [--root <dir>] [--dir <dir of the data files>]
//
// prints the entities, the relations between them, the operations of the APIs and the permissions
// of the default roles as JSON: the groups and the names from the data files, the tables and the
// foreign keys from the migrations, the roles from the role preset seeds, without a database, and
// the operations from `api/schema.graphql` and `api/openapi.yaml`. An operation is classified by
// its name, or by `api/operations.yaml` in the directory of the data files. Its permissions are
// read from the Go code of the API and of its store (permissions.go).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:generate go run . --root ../..

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "figure:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "structure" {
		return runStructure(args[1:], os.Stdout)
	}
	fs := flag.NewFlagSet("figure", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	dir := fs.String("dir", "docs/architecture", "directory of the data files, from the root")
	if err := fs.Parse(args); err != nil {
		return err
	}
	api, err := loadSchema(filepath.Join(*root, "api", "schema.graphql"))
	if err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(*root, *dir, "*.yaml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("no data file in %s", *dir)
	}
	drawn := make(map[string]*figure)
	var problems []error
	var figures []*figure
	var files []dataFile
	for _, path := range paths {
		f, err := loadFigure(path)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		figures = append(figures, f)
		files = append(files, dataFile{name: filepath.Base(path), figure: f})
		for _, p := range f.check(api.schema) {
			problems = append(problems, fmt.Errorf("%s: %s", filepath.Base(path), p))
		}
		drawn[strings.TrimSuffix(path, ".yaml")] = f
	}
	if len(problems) == 0 {
		for _, p := range append(api.schema.undrawn(figures), groups(figures, api.refs)...) {
			problems = append(problems, errors.New(p))
		}
		if _, err := readStructure(*root, filepath.Join(*root, *dir), files); err != nil {
			problems = append(problems, err)
		}
	}
	if err := errors.Join(problems...); err != nil {
		return err
	}
	code, err := drawCode(*root, path.Join(filepath.ToSlash(*dir), "code", "config.yaml"))
	if err != nil {
		return err
	}
	for name, svg := range code {
		if err := os.WriteFile(name, []byte(svg), 0o644); err != nil {
			return err
		}
	}
	fields := belongings(figures)
	for base, f := range drawn {
		for end, l := range map[string]language{".svg": english, ".ko.svg": korean} {
			if err := os.WriteFile(base+end, []byte(f.draw(l, fields)), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
