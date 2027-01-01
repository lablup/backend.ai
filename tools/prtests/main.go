// Command prtests tells which tests `test-db` and `test-short` run on a pull request.
//
// Usage, from the repository root:
//
//	go run ./tools/prtests <merge commit>
//	go run ./tools/prtests short <merge commit>
//	go run ./tools/prtests inputs <merge commit>
//
// `short` prints the runs of `test-short` (`xargs -r -L1 go test -short`): the packages picked by
// the rule of the first item below, no package set aside as slow, and what `inputs` prints, all but
// internal/store/common/sql, which `sql-check` runs. It prints every package but that one for a
// change of go.mod, go.sum, the CI workflow, .github/actions, .github/scripts or a file of
// tools/prtests that is not a document, for a changed, renamed or deleted migration and for a
// commit whose base cannot be compared. It exits with 1 rather than print no line.
//
// `inputs` prints the runs of the tables of inputs.go: the tests that read files or compare code
// outside their package.
//
// Without a subcommand it prints the runs of `test-db`. It compares the merge commit of the pull request with its first parent, the base, and prints one
// line per `go test` run: the arguments of that run. The caller runs every line
// (`xargs -r -L1 go test`). The reasons of the decision go to standard error.
//
//   - A package is run when a file of its directory is changed, a document aside. A change below
//     testdata or internal/sqlgen is one of the package that holds it. A package that imports a
//     changed one is not run, and a deleted package is left out.
//   - internal/store/common/sql is never run: `sql-check` runs it.
//   - internal/worker/app, internal/manager/app and tools/v1db run the tests of their changed test
//     files and of the files that use what these declare, on a line of their own with `-run`.
//     They run every test when a test file is deleted, the TestMain of a changed one is there, or
//     a file that is not Go is changed.
//   - A change of go.mod, go.sum or of a file below internal/dbtest that is not a test runs every
//     package whose tests use the test database, those three aside.
//   - internal/store/common/migrate is run when the pull request changes a migration, a test of it
//     or code its tests depend on. With a new migration or a changed test file it runs the tests
//     of those and the tests without a number, on a line of its own with `-run`. A change of the
//     code around its tests runs all of them.
//   - A new migration also runs internal/dbtest/templatedb.
//   - A changed, renamed or deleted migration, and a commit whose base cannot be compared, run
//     everything a push runs.
//   - With nothing to run it prints no line.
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
	if len(args) == 2 && args[0] == "short" {
		return runShort(ctx, root, args[1], out)
	}
	if len(args) != 1 {
		return errors.New("usage: prtests [short|inputs] <merge commit>")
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
		p, err = decide(ctx, root, pkgs, changes)
		if err != nil {
			return err
		}
	}
	return writePlan(out, p)
}

// writePlan writes the reasons and the runs of a plan.
func writePlan(out output, p plan) error {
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
	return writeRuns(out.runs, inputRuns(changes, nil))
}

func writeRuns(w io.Writer, runs [][]string) error {
	for _, line := range runs {
		if _, err := fmt.Fprintln(w, strings.Join(line, " ")); err != nil {
			return err
		}
	}
	return nil
}
