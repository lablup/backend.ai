package volume_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// newTree returns a Tree of an empty vfolder that holds maxOpen directories open, and its path.
func newTree(t *testing.T, maxOpen int) (*volume.Tree, string) {
	t.Helper()
	root := t.TempDir()
	scope := storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: uuid.UUID{1}}
	vf := entity.NewID[entity.VFolderKind](uuid.UUID{2})
	folder := filepath.Join(root, scope.Kind, scope.ID.String(), vf.String())
	if err := os.MkdirAll(folder, 0o775); err != nil {
		t.Fatal(err)
	}
	tree, err := volume.OpenTree(volume.TreeSpec{VolumeRoot: root, Scope: scope, VFolder: vf, MaxOpenDirs: maxOpen})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tree.Close() })
	return tree, folder
}

// deep makes `top/d/d/...` of depth directories, each with a file and an empty sibling.
func deep(t *testing.T, folder string, depth int) {
	t.Helper()
	p := filepath.Join(folder, "top")
	for range depth {
		if err := os.MkdirAll(filepath.Join(p, "side"), 0o775); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "f"), nil, 0o664); err != nil {
			t.Fatal(err)
		}
		p = filepath.Join(p, "d")
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestDeleteDeeperThanTheOpenDirectories(t *testing.T) {
	const maxOpen = 3
	tree, folder := newTree(t, maxOpen)
	deep(t, folder, 40)
	deepest, most := 0, 0
	tree.OnStep(func(depth, open int) { deepest, most = max(deepest, depth), max(most, open) })
	if err := tree.Delete(t.Context(), "top", true); err != nil {
		t.Fatal(err)
	}
	if got := names(t, folder); len(got) != 0 {
		t.Errorf("left %v", got)
	}
	if deepest < 40 || most > maxOpen {
		t.Errorf("depth %d with %d directories open", deepest, most)
	}
}

// stoppable is a context that is cancelled once stopped is set.
type stoppable struct {
	context.Context
	stopped bool
}

func (s *stoppable) Err() error {
	if s.stopped {
		return context.Canceled
	}
	return nil
}

func TestDeleteStopsWithTheContext(t *testing.T) {
	tree, folder := newTree(t, 3)
	deep(t, folder, 20)
	ctx := &stoppable{Context: t.Context()}
	tree.OnStep(func(depth, _ int) {
		if depth == 10 {
			ctx.stopped = true
		}
	})
	// A cancellation is no error of the server.
	if err := tree.Delete(ctx, "top", true); err == nil || !strings.Contains(err.Error(), "storage-proxy-file_purge_conflict") {
		t.Fatalf("a cancelled deletion: %v", err)
	}
	// Nothing is renamed: what is left is under the names it had.
	err := filepath.WalkDir(folder, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != folder && !slices.Contains([]string{"top", "d", "f", "side"}, d.Name()) {
			t.Errorf("unexpected name %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(folder, "top", strings.Repeat("d/", 9))); err != nil {
		t.Errorf("the directories above the stop are gone: %v", err)
	}
}

func TestDeleteRefusesAReplacedDirectory(t *testing.T) {
	tree, folder := newTree(t, 1)
	deep(t, folder, 6)
	away := filepath.Join(t.TempDir(), "away")
	moved := false
	tree.OnStep(func(depth, _ int) {
		if depth != 6 || moved {
			return
		}
		moved = true
		// The second directory is closed by now. Move it and put another one in its place.
		if err := os.Rename(filepath.Join(folder, "top", "d"), away); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(folder, "top", "d", "new"), 0o775); err != nil {
			t.Fatal(err)
		}
	})
	err := tree.Delete(t.Context(), "top", true)
	if err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(folder, "top", "d", "new")); err != nil {
		t.Errorf("the new directory is gone: %v", err)
	}
}

// Entries that are listed and cannot be read, as a stale cache of NFS shows them, end the deletion.
func TestDeleteWithoutProgressEnds(t *testing.T) {
	tree, folder := newTree(t, 0)
	deep(t, folder, 1)
	tree.FailStat(unix.ENOENT)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	err := tree.Delete(ctx, "top", true)
	if err == nil || !strings.Contains(err.Error(), "storage-proxy-file_purge_conflict: the entries") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(folder, "top", "f")); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
}

// A FIFO is refused at once: an open that blocked would hang the test.
func TestAFIFOIsNotADirectory(t *testing.T) {
	tree, folder := newTree(t, 0)
	if err := unix.Mkfifo(filepath.Join(folder, "fifo"), 0o664); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"list":        second(tree.List(t.Context(), volume.ListInput{Dir: "fifo", Limit: 1})),
		"list below":  second(tree.List(t.Context(), volume.ListInput{Dir: "fifo/x", Limit: 1})),
		"mkdir below": tree.Mkdir("fifo/x"),
	} {
		if err == nil || !strings.Contains(err.Error(), "bad-request") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := tree.Delete(t.Context(), "fifo", false); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestRenameWithoutTheExclusiveFlag(t *testing.T) {
	tree, folder := newTree(t, 0)
	tree.WithoutExclusiveRename()
	for _, d := range []string{"d", "e"} {
		if err := tree.Mkdir(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(folder, f), []byte(f), 0o664); err != nil {
			t.Fatal(err)
		}
	}
	for from, to := range map[string]string{"a": "b", "d": "e", "b": "e"} {
		if err := tree.Rename(from, to); err == nil || !strings.Contains(err.Error(), "conflict") {
			t.Errorf("%s onto %s: %v", from, to, err)
		}
	}
	if err := tree.Rename("a", "d/a"); err != nil {
		t.Fatal(err)
	}
	if err := tree.Rename("d", "g"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, folder); !slices.Equal(got, []string{"b", "e", "g"}) {
		t.Errorf("entries = %v", got)
	}
	if data, err := os.ReadFile(filepath.Join(folder, "g", "a")); err != nil || string(data) != "a" {
		t.Errorf("g/a = %q %v", data, err)
	}
}

func TestRenameByLinkWhenTheUnlinkFails(t *testing.T) {
	cases := map[string]struct {
		// unlink is what the unlink of the old name returns, removed whether it removed it.
		unlink  error
		removed bool
		stat    error
		fails   bool
		want    []string
	}{
		"the old name is gone already":   {unlink: unix.ENOENT, removed: true, want: []string{"b"}},
		"the old name is still there":    {unlink: unix.EIO, fails: true, want: []string{"a"}},
		"the old name was removed":       {unlink: unix.EIO, removed: true, fails: true, want: []string{"b"}},
		"the old name cannot be checked": {unlink: unix.EIO, stat: unix.EIO, fails: true, want: []string{"a", "b"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tree, folder := newTree(t, 0)
			tree.WithoutExclusiveRename()
			tree.FailUnlinkSource(c.unlink, c.removed)
			if c.stat != nil {
				tree.FailStat(c.stat)
			}
			if err := os.WriteFile(filepath.Join(folder, "a"), []byte("data"), 0o664); err != nil {
				t.Fatal(err)
			}
			if err := tree.Rename("a", "b"); (err != nil) != c.fails {
				t.Errorf("error = %v", err)
			}
			got := names(t, folder)
			if !slices.Equal(got, c.want) {
				t.Fatalf("entries = %v, want %v", got, c.want)
			}
			for _, n := range got {
				if data, err := os.ReadFile(filepath.Join(folder, n)); err != nil || string(data) != "data" {
					t.Errorf("%s = %q %v", n, data, err)
				}
			}
		})
	}
}

func TestFullVolumeIsItsOwnError(t *testing.T) {
	for _, cause := range []error{syscall.ENOSPC, syscall.EDQUOT} {
		err := volume.FileError(errcode.Create, cause)
		if !strings.HasPrefix(err.Error(), "storage-proxy-space_create_conflict: insufficient_storage") {
			t.Errorf("%v: %v", cause, err)
		}
	}
}
