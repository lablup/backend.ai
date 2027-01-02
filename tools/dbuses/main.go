// Command dbuses writes uses_gen_test.go into every package whose test binary calls
// dbtest.New or dbtest.ReadOnly. The file passes `dbtest.Uses` the hash of every table the
// binary can read, so the binary changes, and its tests run again, when one of them changes.
// It takes the place of a stale one and removes the one of a package that no longer needs it.
//
// Usage, from any directory of the module:
//
//	go generate ./tools/dbuses
//
// It passes the hash of the whole schema when the tables cannot be decided (`scan.go`), and the
// hash of what builds the template (`template.go`) to every package. It fails when the packages
// that take the whole schema differ from the list of `allow.go`.
//
// Code that reads a file makes a test binary take the whole schema: keep it out of what a store
// test imports. Spell the table names of a new test so that its package registers tables, and
// add to `allow.go` only when that is not possible.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/tools/internal/migration"
)

//go:generate go run github.com/lablup/backend.ai/tools/dbuses

func main() {
	if err := run(context.Background(), wholeSchemaPackages()); err != nil {
		fmt.Fprintln(os.Stderr, "dbuses:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, allowed map[string][]reason) error {
	root, err := moduleRoot(ctx)
	if err != nil {
		return err
	}
	hashes, err := migration.ParseHashes(os.DirFS(filepath.Join(root, "migrations")))
	if err != nil {
		return err
	}
	module, err := listModule(ctx, root)
	if err != nil {
		return err
	}
	s, err := newScanner(module, hashes)
	if err != nil {
		return err
	}
	if s.template, err = templateLine(ctx, root, module.path); err != nil {
		return err
	}
	return s.generate(allowed)
}

func moduleRoot(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "go", "env", "GOMOD").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	return filepath.Dir(strings.TrimSpace(string(out))), nil
}

// goPackage is what `go list` tells of a package.
type goPackage struct {
	Dir          string
	ImportPath   string
	Name         string
	GoFiles      []string
	TestGoFiles  []string
	XTestGoFiles []string
	Deps         []string
}

// module is the packages of the module by import path, and the dependencies of their test
// binaries.
type module struct {
	path     string
	root     string // directory
	packages map[string]goPackage
	tests    map[string][]string
}

// paths returns the import paths of the packages in order.
func (m module) paths() []string {
	out := make([]string, 0, len(m.packages))
	for path := range m.packages {
		out = append(out, path)
	}
	slices.Sort(out)
	return out
}

// listModule lists the packages of the module, the integration tests included.
func listModule(ctx context.Context, root string) (module, error) {
	m := module{path: "github.com/lablup/backend.ai", root: root, packages: map[string]goPackage{}, tests: map[string][]string{}}
	cmd := exec.CommandContext(ctx, "go", "list", "-tags", "integration", "-test", "-deps",
		"-json=Dir,ImportPath,Name,GoFiles,TestGoFiles,XTestGoFiles,Deps", "./...")
	cmd.Dir = root
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return module{}, fmt.Errorf("go list: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p goPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return m, nil
		} else if err != nil {
			return module{}, fmt.Errorf("go list: %w", err)
		}
		m.add(p)
	}
}

// add records a package of the module. A test variant is named `path [binary.test]` and the
// test binary `path.test`.
func (m module) add(p goPackage) {
	if !strings.HasPrefix(p.ImportPath, m.path+"/") || strings.Contains(p.ImportPath, " ") {
		return
	}
	path, binary := strings.CutSuffix(p.ImportPath, ".test")
	if !binary {
		m.packages[p.ImportPath] = p
		return
	}
	for _, dep := range p.Deps {
		dep, _, _ = strings.Cut(dep, " ")
		if strings.HasPrefix(dep, m.path+"/") {
			m.tests[path] = append(m.tests[path], dep)
		}
	}
	slices.Sort(m.tests[path])
	m.tests[path] = slices.Compact(m.tests[path])
}
