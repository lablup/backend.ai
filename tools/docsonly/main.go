// Command docsonly tells whether a pull request changes only files under the given directories.
//
// Usage, from the repository root:
//
//	go run ./tools/docsonly <merge commit> <directory/>...
//
// It compares the merge commit of the pull request with its first parent, the base, and prints
// "true" when every changed path starts with one of the directories and none is a Go file, which
// `./...` would build and test, else "false". A renamed file counts with both paths. It fails,
// printing nothing, when the commit is not a merge of two parents or git fails.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	only, err := run(context.Background(), ".", os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "docsonly:", err)
		os.Exit(1)
	}
	fmt.Println(only)
}

func run(ctx context.Context, root string, args []string) (bool, error) {
	if len(args) < 2 {
		return false, errors.New("usage: docsonly <merge commit> <directory/> [<directory/> ...]")
	}
	dirs := args[1:]
	for _, dir := range dirs {
		if dir == "/" || !strings.HasSuffix(dir, "/") {
			return false, fmt.Errorf("%q is not a directory ending in /", dir)
		}
	}
	paths, err := changedPaths(ctx, root, args[0])
	if err != nil {
		return false, err
	}
	return onlyDocs(paths, dirs), nil
}

// changedPaths lists the paths the merge commit changes against its first parent.
func changedPaths(ctx context.Context, root, commit string) ([]string, error) {
	line, err := git(ctx, root, "rev-list", "--parents", "--max-count=1", "--end-of-options", commit)
	if err != nil {
		return nil, err
	}
	// The commit and its parents.
	hashes := strings.Fields(line)
	if len(hashes) != 3 {
		return nil, fmt.Errorf("%s is not a merge commit of two parents", commit)
	}
	// Without rename detection a moved file is listed under its old path too, and -z keeps a path
	// with a newline or another special character whole.
	out, err := git(ctx, root, "diff", "--name-only", "-z", "--no-renames", "--ignore-submodules=none",
		hashes[1], hashes[0], "--")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, path := range strings.Split(out, "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// onlyDocs reports whether there is a path and every path is a file under one of the directories
// that is not a Go file.
func onlyDocs(paths, dirs []string) bool {
	for _, path := range paths {
		if !under(path, dirs) || strings.HasSuffix(path, ".go") {
			return false
		}
	}
	return len(paths) > 0
}

func under(path string, dirs []string) bool {
	for _, dir := range dirs {
		if strings.HasPrefix(path, dir) {
			return true
		}
	}
	return false
}

func git(ctx context.Context, root string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}
