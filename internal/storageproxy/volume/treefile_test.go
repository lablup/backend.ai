package volume_test

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// content reads the file p of the tree.
func content(t *testing.T, tree *volume.Tree, p string) string {
	t.Helper()
	f, err := tree.OpenFile(p)
	if err != nil {
		t.Fatalf("open %s: %v", p, err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if f.Size != int64(len(b)) || f.ModTime.IsZero() || f.Inode == 0 {
		t.Errorf("open %s: size %d, modified %v, inode %d", p, f.Size, f.ModTime, f.Inode)
	}
	return string(b)
}

// special makes a directory, a FIFO, a socket and links in the folder.
func special(t *testing.T, folder string) {
	t.Helper()
	outside := filepath.Join(t.TempDir(), "secret")
	for _, err := range []error{
		os.Mkdir(filepath.Join(folder, "d"), 0o775),
		os.WriteFile(filepath.Join(folder, "d", "f"), []byte("data"), 0o664),
		os.WriteFile(outside, []byte("secret"), 0o664),
		unix.Mkfifo(filepath.Join(folder, "fifo"), 0o664),
		os.Symlink(outside, filepath.Join(folder, "out")),
		os.Symlink("d/f", filepath.Join(folder, "in")),
		os.Symlink("d", filepath.Join(folder, "dl")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	// The path of a socket is short, so it is bound from the folder.
	t.Chdir(folder)
	ln, err := net.Listen("unix", "sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

// openError opens the file p, closes it and returns the error of the open.
func openError(tree *volume.Tree, p string) error {
	f, err := tree.OpenFile(p)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return nil
}

// Only a regular file is opened, no link is followed and a FIFO does not block.
func TestOpenFile(t *testing.T) {
	tree, folder := newTree(t, 0)
	special(t, folder)
	if got := content(t, tree, "d/f"); got != "data" {
		t.Errorf("d/f = %q", got)
	}
	for p, want := range map[string]string{
		".": "bad-request", "d": "bad-request", "fifo": "bad-request", "sock": "bad-request", "out": "bad-request",
		"in": "bad-request", "dl/f": "bad-request", "none": "not-found", "d/f/x": "bad-request",
	} {
		if err := openError(tree, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("open %s: %v, want %s", p, err, want)
		}
	}
}

// What was replaced between the look and the open is checked on what was opened.
func TestOpenFileChecksWhatItOpened(t *testing.T) {
	tree, folder := newTree(t, 0)
	special(t, folder)
	tree.StatAs()
	for _, p := range []string{"d", "fifo", "out", "in"} {
		if err := openError(tree, p); err == nil || !strings.Contains(err.Error(), "bad-request") {
			t.Errorf("open %s: %v", p, err)
		}
	}
}

func TestOpenTreeByTheRelativePath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, err := range []error{
		os.MkdirAll(filepath.Join(root, "ab", "cd"), 0o775),
		os.WriteFile(filepath.Join(root, "ab", "cd", "f"), []byte("data"), 0o664),
		os.WriteFile(filepath.Join(outside, "f"), []byte("secret"), 0o664),
		os.Symlink(outside, filepath.Join(root, "ab", "link")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(rel string) (*volume.Tree, error) {
		return volume.OpenTree(volume.TreeSpec{
			VolumeRoot: root, Scope: storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: uuid.UUID{1}},
			VFolder: entity.NewID[entity.VFolderKind](uuid.UUID{2}), RelativePath: rel,
		})
	}
	tree, err := open("ab/cd")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tree.Close() }()
	if got := content(t, tree, "f"); got != "data" {
		t.Errorf("f = %q", got)
	}
	for _, rel := range []string{"/" + outside, "..", "ab/../..", "ab/./cd", "ab//cd", `ab\cd`, ".bai", "ab/link"} {
		got, err := open(rel)
		if err == nil {
			t.Cleanup(func() { _ = got.Close() })
			t.Errorf("open %q succeeded", rel)
		}
	}
}

// ends is a context that is cancelled after the number of checks in left.
type ends struct {
	context.Context
	left int
}

func (e *ends) Err() error {
	if e.left == 0 {
		return context.Canceled
	}
	e.left--
	return nil
}

// A listing stops reading when its context ends, in the read of the names and in the read of the entries.
func TestListStopsWithTheContext(t *testing.T) {
	tree, folder := newTree(t, 0)
	for _, f := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(folder, f), nil, 0o664); err != nil {
			t.Fatal(err)
		}
	}
	for _, left := range []int{0, 2, 3} {
		ctx := &ends{Context: t.Context(), left: left}
		page, err := tree.List(ctx, volume.ListInput{Dir: ".", Limit: 10})
		if err == nil || !strings.Contains(err.Error(), "storage-proxy-file_search_conflict") || len(page.Entries) != 0 {
			t.Errorf("cancelled after %d checks: %d entries, %v", left, len(page.Entries), err)
		}
	}
}
