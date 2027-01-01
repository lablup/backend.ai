package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// change is a file the pull request changes. A renamed file is a deleted one and an added one.
type change struct {
	// status is the letter of `git diff --name-status`: A, D, M or T.
	status string
	path   string
}

const (
	added   = "A"
	deleted = "D"
)

// changedFiles lists the files the merge commit changes against its first parent.
func changedFiles(ctx context.Context, root, commit string) ([]change, error) {
	line, err := command(ctx, root, "git", "rev-list", "--parents", "--max-count=1", "--end-of-options", commit)
	if err != nil {
		return nil, err
	}
	// The commit and its parents.
	hashes := strings.Fields(line)
	if len(hashes) != 3 {
		return nil, fmt.Errorf("%s is not a merge commit of two parents", commit)
	}
	out, err := command(ctx, root, "git", "diff", "--name-status", "-z", "--no-renames",
		"--ignore-submodules=none", hashes[1], hashes[0], "--")
	if err != nil {
		return nil, err
	}
	// -z separates the status and the path of every file with NUL.
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if out == "" {
		return nil, nil
	}
	if len(fields)%2 != 0 {
		return nil, fmt.Errorf("git diff: %d fields do not pair", len(fields))
	}
	changes := make([]change, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		changes = append(changes, change{status: fields[i], path: fields[i+1]})
	}
	return changes, nil
}

// listPackages returns the import paths of the packages of the module.
func listPackages(ctx context.Context, root string) ([]string, error) {
	out, err := command(ctx, root, "go", "list", "./...")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// listDBPackages returns the import paths of the packages of the module whose tests depend on the
// package that makes the test databases.
func listDBPackages(ctx context.Context, root string) ([]string, error) {
	out, err := command(ctx, root, "go", "list", "-test", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "./...")
	if err != nil {
		return nil, err
	}
	var pkgs []string
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// The test binary of a package is listed as `<import path>.test`.
		pkg, isTest := strings.CutSuffix(fields[0], ".test")
		if isTest && slices.Contains(fields[1:], module+testdbDir) {
			pkgs = append(pkgs, pkg)
		}
	}
	return pkgs, nil
}

func command(ctx context.Context, root, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("%s %s: %s", name, args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return string(out), nil
}
