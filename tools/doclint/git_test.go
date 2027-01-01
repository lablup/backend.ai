package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/tools/internal/spec"
)

func TestGitObjects(t *testing.T) {
	files := []struct{ path, content string }{
		{"empty.md", ""},
		{"no newline.md", "one\ntwo"},
		{"한글 문서.md", "# 가\n\n본문\n"},
		{"header.md", "abc blob 3\n\nend\n"},
	}
	root := newRepo(t)
	names := make([]string, len(files))
	want := make([]string, len(files))
	for i, file := range files {
		writeFile(t, root, file.path, file.content)
		names[i], want[i] = ":./"+file.path, file.content
	}
	gitIn(t, root, "add", ".")

	got, err := gitObjects(root, names)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}

	sc := &scope{root: root, staged: true}
	sc.spec, err = spec.LoadFile(filepath.Join(root, spec.FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		writeFile(t, root, file.path, "unstaged\n")
		data, err := sc.read(file.path)
		if err != nil || string(data) != file.content {
			t.Errorf("read(%q) = %q, %v, want %q", file.path, data, err, file.content)
		}
	}

	if _, err := gitObjects(root, []string{names[0], ":./no such.md"}); err == nil || !strings.Contains(err.Error(), "no such.md") {
		t.Errorf("missing object: got %v", err)
	}
	if got, err := gitObjects("no such directory", nil); err != nil || len(got) != 0 {
		t.Errorf("no names: got %q, %v", got, err)
	}
}
