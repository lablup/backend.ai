package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type repo struct {
	t    *testing.T
	root string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "test")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "test@example.com")
	}
	r := repo{t: t, root: t.TempDir()}
	r.git("init", "--quiet", "--initial-branch=base")
	for _, path := range []string{"main.go", "proposals/old.md"} {
		r.write(path, "content of "+path+"\n")
	}
	r.commit()
	r.git("switch", "--quiet", "--create", "pr")
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (r repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit() {
	r.t.Helper()
	r.git("add", "--all")
	r.git("commit", "--quiet", "--allow-empty", "--message=change")
}

// merge makes the merge commit of a pull request: the base first, the branch second.
func (r repo) merge() {
	r.t.Helper()
	r.git("switch", "--quiet", "--detach", "base")
	r.git("merge", "--quiet", "--no-ff", "--message=merge", "pr")
}

func TestRun(t *testing.T) {
	write := func(paths ...string) func(repo) {
		return func(r repo) {
			for _, path := range paths {
				r.write(path, "new\n")
			}
			r.commit()
		}
	}
	move := func(from, to string) func(repo) {
		return func(r repo) {
			r.write(filepath.Join(filepath.Dir(to), ".keep"), "")
			r.git("mv", from, to)
			r.git("rm", "--cached", "--quiet", "--ignore-unmatch", filepath.Join(filepath.Dir(to), ".keep"))
			r.git("commit", "--quiet", "--message=move")
		}
	}
	tests := []struct {
		name   string
		change func(repo)
		want   bool
	}{
		{name: "proposals", change: write("proposals/a.md", "proposals/BEP-1/b.svg"), want: true},
		{name: "changelog fragment", change: write("changes/unreleased/BAI-1.doc.md"), want: true},
		{name: "both directories", change: write("proposals/a.md", "changes/unreleased/BAI-1.doc.md"), want: true},
		{name: "newline inside proposals", change: write("proposals/a\nb.md"), want: true},
		{name: "documents and Go", change: write("proposals/a.md", "main.go")},
		{name: "migration", change: write("proposals/a.md", "migrations/0001_a.sql")},
		{name: "migration documents", change: write("migrations/docs/0001.md")},
		{name: "another changes file", change: write("changes/README.md")},
		{name: "similar directory", change: write("proposals-x/a.md")},
		{name: "nested directory", change: write("internal/proposals/a.md")},
		{name: "file named like a directory", change: write("changes/unreleased")},
		{name: "newline before the directory name", change: write("x\nproposals/a.md")},
		{name: "quote before the directory name", change: write(`"proposals/a" .md`)},
		{name: "Go moved into proposals", change: move("main.go", "proposals/main.go")},
		{name: "new Go in proposals", change: write("proposals/a.md", "proposals/x/x_test.go")},
		{name: "moved out of proposals", change: move("proposals/old.md", "docs/old.md")},
		{name: "moved inside proposals", change: move("proposals/old.md", "proposals/new.md"), want: true},
		{name: "deleted Go", change: func(r repo) { r.git("rm", "--quiet", "main.go"); r.commit() }},
		{name: "no change", change: func(r repo) { r.commit() }},
		{name: "Go in an earlier commit", change: func(r repo) { write("main.go")(r); write("proposals/a.md")(r) }},
		{name: "base moved after the branch", change: func(r repo) {
			write("proposals/a.md")(r)
			r.git("switch", "--quiet", "base")
			write("other.go")(r)
		}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			tt.change(r)
			r.merge()
			got, err := run(t.Context(), r.root, []string{"HEAD", "proposals/", "changes/unreleased/"})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("docs only = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunError(t *testing.T) {
	r := newRepo(t)
	r.write("proposals/a.md", "new\n")
	r.commit()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no directory", args: []string{"HEAD"}, want: "usage"},
		{name: "directory without slash", args: []string{"HEAD", "proposals"}, want: "not a directory"},
		{name: "empty directory", args: []string{"HEAD", ""}, want: "not a directory"},
		{name: "not a merge commit", args: []string{"HEAD", "proposals/"}, want: "not a merge commit"},
		{name: "unknown commit", args: []string{"missing", "proposals/"}, want: "git rev-list"},
		{name: "option as commit", args: []string{"--all", "proposals/"}, want: "git rev-list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := run(t.Context(), r.root, tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want containing %q", err, tt.want)
			}
			if got {
				t.Error("docs only = true on an error")
			}
		})
	}
}
