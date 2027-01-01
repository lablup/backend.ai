// Command prtests tells which tests `test-db` runs on a pull request.
//
// Usage, from the repository root:
//
//	go run ./tools/prtests <merge commit>
//
// It compares the merge commit of the pull request with its first parent, the base, and prints one
// line per `go test` run: the arguments of that run. The caller runs every line
// (`xargs -L1 go test`). The reasons of the decision go to standard error.
//
//   - The packages are those of `go list ./...` without internal/store/common/sql, which
//     `sql-check` runs.
//   - internal/worker/app, internal/manager/app and tools/v1db are left out, unless the pull
//     request changes a test file of the package.
//   - internal/store/common/migrate is left out when the pull request changes no migration, no
//     test of it and no code its tests depend on. With a new migration or a changed test file it
//     runs the tests of those and the tests without a number, on a line of its own with `-run`.
//     A change of the code around its tests runs all of them.
//   - A changed, renamed or deleted migration, and a commit whose base cannot be compared, run
//     everything a push runs.
//
// It exits with 1, printing no line, when a new migration has no test `TestMigration<number>...`.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const module = "github.com/lablup/backend.ai/"

func main() {
	if err := run(context.Background(), ".", os.Args[1:], output{runs: os.Stdout, reasons: os.Stderr}); err != nil {
		fmt.Fprintln(os.Stderr, "prtests:", err)
		os.Exit(1)
	}
}

// output is where run writes the runs of `go test` and why.
type output struct {
	runs    io.Writer
	reasons io.Writer
}

func run(ctx context.Context, root string, args []string, out output) error {
	if len(args) == 2 && args[0] == "inputs" {
		return runInputs(ctx, root, args[1], out)
	}
	if len(args) != 1 {
		return errors.New("usage: prtests [inputs] <merge commit>")
	}
	pkgs, err := listPackages(ctx, root)
	if err != nil {
		return err
	}
	changes, err := changedFiles(ctx, root, args[0])
	var p plan
	if err != nil {
		p = everything(pkgs, fmt.Sprintf("the base cannot be compared: %v", err))
	} else {
		p, err = decide(root, pkgs, changes)
		if err != nil {
			return err
		}
	}
	for _, reason := range p.reasons {
		if _, err := fmt.Fprintln(out.reasons, "prtests:", reason); err != nil {
			return err
		}
	}
	return writeRuns(out.runs, p.runs)
}

// runInputs writes the runs of the tables of inputs.go: `prtests inputs <merge commit>`.
func runInputs(ctx context.Context, root, commit string, out output) error {
	changes, err := changedFiles(ctx, root, commit)
	if err != nil {
		if _, err := fmt.Fprintln(out.reasons, "prtests: every input: the base cannot be compared:", err); err != nil {
			return err
		}
		changes = everyInput()
	}
	return writeRuns(out.runs, inputRuns(changes))
}

func writeRuns(w io.Writer, runs [][]string) error {
	for _, line := range runs {
		if _, err := fmt.Fprintln(w, strings.Join(line, " ")); err != nil {
			return err
		}
	}
	return nil
}
