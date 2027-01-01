package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// countGit puts a git wrapper first on PATH and returns the number of calls made so far.
func countGit(t *testing.T) func() int {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := fmt.Sprintf("#!/bin/sh\necho >>'%s'\nexec '%s' \"$@\"\n", log, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		data, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Count(string(data), "\n")
	}
}

// stagedGitCalls runs a staged check over count English documents changed alone, beside count
// unchanged knowledge documents, and returns the number of git processes it started.
func stagedGitCalls(t *testing.T, count int) int {
	t.Helper()
	root := newRepo(t)
	writeFile(t, root, "src/a.go", "package a\n")
	var want strings.Builder
	for i := range count {
		writeFile(t, root, fmt.Sprintf("docs/%03d.md", i), "# A\n")
		writeFile(t, root, fmt.Sprintf("docs/%03d.ko.md", i), "# 가\n")
		writeFile(t, root, fmt.Sprintf("k/%03d/KNOWLEDGE.md", i), fmt.Sprintf(
			"---\nname: sample-%d\ntype: guide\ndescription: Sample %d.\nscope: k/%03d\ngenerated:\n  by: human:x\n  at: 2026-01-02\nsources:\n  - src/a.go\n---\n\n# Body\n", i, i, i))
		writeFile(t, root, fmt.Sprintf("k/%03d/KNOWLEDGE.ko.md", i), "# 가\n")
		fmt.Fprintf(&want, "docs/%03d.md: changed without docs/%03d.ko.md\n", i, i)
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "base")
	for i := range count {
		writeFile(t, root, fmt.Sprintf("docs/%03d.md", i), "# A\n\nMore.\n")
	}
	gitIn(t, root, "add", ".")
	calls := countGit(t)
	out, failed := runCheck(t, root, "--staged")
	if !failed || out != want.String() {
		t.Fatalf("failed=%v out=%q, want %q", failed, out, want.String())
	}
	return calls()
}

func TestStagedGitCallsDoNotGrow(t *testing.T) {
	var one, many int
	t.Run("one", func(t *testing.T) { one = stagedGitCalls(t, 1) })
	t.Run("hundred", func(t *testing.T) { many = stagedGitCalls(t, 100) })
	t.Logf("git calls: 1 document %d, 100 documents %d", one, many)
	if one == 0 || one != many {
		t.Fatalf("git calls: 1 document %d, 100 documents %d", one, many)
	}
}
