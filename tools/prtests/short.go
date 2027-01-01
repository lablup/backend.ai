package main

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// everyShortInputs is the files and directories whose change runs every short test: the
// dependencies, the CI setup of the run and this command.
func everyShortInputs() []string {
	return []string{
		"go.mod", "go.sum", ".github/workflows/ci.yml", ".github/actions", ".github/scripts", "tools/prtests",
	}
}

// everyShortReason returns why the changes run every short test, or "".
func everyShortReason(changes []change) string {
	for _, c := range changes {
		if !strings.HasSuffix(c.path, ".md") &&
			slices.ContainsFunc(everyShortInputs(), func(input string) bool { return covers(input, c.path) }) {
			return c.path + " is changed"
		}
	}
	if _, rewritten := sortChanges(changes); rewritten != "" {
		return "a merged migration is changed: " + rewritten
	}
	return ""
}

// decideShort returns the runs of `go test -short` for the changes of a pull request. `sql-check`
// runs the tests of sqlDir on every pull request, so no run holds it.
func decideShort(pkgs []string, changes []change) plan {
	if reason := everyShortReason(changes); reason != "" {
		return everything(pkgs, reason)
	}
	exists := map[string]bool{}
	for _, pkg := range pkgs {
		exists[strings.TrimPrefix(pkg, module)] = true
	}
	var p plan
	var changed []string
	dirs := packageDirs(pkgs, changes)
	for i, c := range changes {
		if dir := dirs[i]; exists[dir] && !slices.Contains(changed, dir) {
			changed = append(changed, dir)
			reason := "runs " + dir
			if dir == sqlDir {
				reason = "sql-check runs " + dir
			}
			p.reasons = append(p.reasons, reason+": "+c.path+" is changed")
		}
	}
	for _, run := range inputRuns(changes, changed) {
		if run = without(run, sqlDir); len(run) > 0 {
			p.runs = append(p.runs, run)
		}
	}
	p.reasons = append(p.reasons, "runs the tests of tools/prtests/inputs.go")
	return p
}

// runShort writes the runs of `test-short`: `prtests short <merge commit>`.
func runShort(ctx context.Context, root, commit string, out output) error {
	pkgs, err := listPackages(ctx, root)
	if err != nil {
		return err
	}
	var p plan
	changes, err := changedFiles(ctx, root, commit)
	if err != nil {
		p = everything(pkgs, "the base cannot be compared: "+err.Error())
	} else {
		p = decideShort(pkgs, changes)
	}
	if len(p.runs) == 0 || len(p.runs[0]) == 0 {
		return errors.New("no short test to run")
	}
	return writePlan(out, p)
}
