// Command migrationdeps fails when a package depends on the migration files without an entry of
// allowed.go.
//
// It reads `go list -test -deps -tags integration ./...`, so a dependency through any number of
// packages counts, and a dependency of a test file counts for the package of its directory.
// depguard rejects a direct import only (`.golangci.yml`, rule `migrations`).
//
// Usage, from any directory of the module:
//
//	go run ./tools/migrationdeps
//
// It exits with 1 and prints one line per problem:
//
//   - a package without an entry depends on the migrations, with the shortest import path;
//   - an entry is not needed any more;
//   - the `direct` field of an entry does not match the imports of the package.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	ok, err := run(context.Background(), ".", os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrationdeps:", err)
		os.Exit(2)
	}
	if !ok {
		os.Exit(1)
	}
}

// run checks the module of dir and writes the problems to w. ok is false when there is one.
func run(ctx context.Context, dir string, w io.Writer) (bool, error) {
	root, err := moduleRoot(ctx, dir)
	if err != nil {
		return false, err
	}
	g, err := listGraph(ctx, root)
	if err != nil {
		return false, err
	}
	problems := check(g, allowed())
	for _, p := range problems {
		if _, err := fmt.Fprintln(w, p); err != nil {
			return false, err
		}
	}
	return len(problems) == 0, nil
}

func moduleRoot(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "env", "GOMOD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	return filepath.Dir(strings.TrimSpace(string(out))), nil
}

// listGraph returns the imports of every package of the module of root and of their
// dependencies, test packages included.
func listGraph(ctx context.Context, root string) (graph, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-test", "-deps", "-tags", "integration",
		"-json=ImportPath,Imports", "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, stderr.String())
	}
	g := graph{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p struct {
			ImportPath string
			Imports    []string
		}
		if err := dec.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				return g, nil
			}
			return nil, fmt.Errorf("decode the output of go list: %w", err)
		}
		g[p.ImportPath] = p.Imports
	}
}
