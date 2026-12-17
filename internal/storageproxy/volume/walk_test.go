package volume_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// canceller ends a context from a callback.
type canceller struct{ cancel context.CancelFunc }

// closeNow closes c.
func closeNow(c io.Closer) { defer func() { _ = c.Close() }() }

func partial(t *testing.T, root string, n byte, attempt string) string {
	t.Helper()
	dir := filepath.Join(root, rel(n)+".partial-"+attempt)
	write(t, filepath.Join(dir, "half"), "half")
	return dir
}

func TestCloneRemovesEveryLeftoverCopy(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2), "a"), "a")
	partial(t, root, 3, "1")
	partial(t, root, 3, "7")
	other := partial(t, root, 4, "1")
	if err := clone(v, 2, 3, 8); err != nil {
		t.Fatal(err)
	}
	if got := leftovers(t, root); len(got) != 1 || got[0] != id(4).String()+".partial-1" {
		t.Errorf("leftovers = %v, want only the copy of the other vfolder", got)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a copy of another vfolder was removed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, rel(3), "a")); err != nil || string(got) != "a" {
		t.Errorf("clone = %q (%v)", got, err)
	}
}

func TestCloneRemovesLeftoverCopiesWhenTheVFolderExists(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	create(t, v, 3)
	partial(t, root, 3, "4")
	if err := clone(v, 2, 3, 5); err != nil {
		t.Fatal(err)
	}
	if got := leftovers(t, root); len(got) != 0 {
		t.Errorf("leftovers = %v", got)
	}
}

func TestACancelledCloneLeavesItsCopyAndTheNextAttemptRemovesIt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := canceller{cancel: cancel}
	v, root := newVFS(t, func(string) { stop.cancel() })
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2), "a"), "a")
	write(t, filepath.Join(root, rel(2), "b"), "b")
	_, err := v.CloneFolder(ctx, volume.Clone{Folder: volume.Folder{Scope: scope(), VFolder: vf(3)}, Source: rel(2), Attempt: 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CloneFolder() = %v, want context.Canceled", err)
	}
	if got := leftovers(t, root); len(got) != 1 {
		t.Fatalf("leftovers = %v, want the copy of the cancelled attempt", got)
	}
	if _, err := os.Lstat(filepath.Join(root, rel(3))); !os.IsNotExist(err) {
		t.Errorf("a cancelled clone made the vfolder: %v", err)
	}
	if err := clone(v, 2, 3, 2); err != nil {
		t.Fatal(err)
	}
	if got := leftovers(t, root); len(got) != 0 {
		t.Errorf("leftovers after the next attempt = %v", got)
	}
}

func TestCloneRefusesWhatTheGroupCannotRead(t *testing.T) {
	cases := map[string]func(t *testing.T, src string){
		"a file without group read": func(t *testing.T, src string) {
			write(t, filepath.Join(src, "private"), "x")
			if err := os.Chmod(filepath.Join(src, "private"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a directory without group search": func(t *testing.T, src string) {
			write(t, filepath.Join(src, "dir", "a"), "x")
			if err := os.Chmod(filepath.Join(src, "dir"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			v, root := newVFS(t, nil)
			create(t, v, 2)
			setup(t, filepath.Join(root, rel(2)))
			if got := code(clone(v, 2, 3, 1)); got != storageproxy.CodePermissionDenied {
				t.Errorf("code = %q, want %q", got, storageproxy.CodePermissionDenied)
			}
			if _, err := os.Lstat(filepath.Join(root, rel(3))); !os.IsNotExist(err) {
				t.Errorf("the vfolder exists after the refusal: %v", err)
			}
		})
	}
}

func TestCloneOfAFileLargerThanTheChunk(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	data := bytes.Repeat([]byte("0123456789abcdef"), (17<<20)/16+1)
	if err := os.WriteFile(filepath.Join(root, rel(2), "big"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := clone(v, 2, 3, 1); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, rel(3), "big"))
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("the copy of the large file differs (%v)", err)
	}
}

// deepVFS is a volume that allows nesting of two directories.
func deepVFS(t *testing.T) (*volume.VFS, string) {
	t.Helper()
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid(), MaxDepth: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v.Close() })
	return v, root
}

func TestDeepVFolderFailsAClone(t *testing.T) {
	v, root := deepVFS(t)
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2), "a", "b", "c", "d", "file"), "x")
	if got := code(clone(v, 2, 3, 1)); got != storageproxy.CodeTooDeep {
		t.Errorf("clone code = %q, want %q", got, storageproxy.CodeTooDeep)
	}
	if got := leftovers(t, root); len(got) != 0 {
		t.Errorf("leftovers = %v", got)
	}
}

func TestUsageSkipsAVFolderThatIsTooDeep(t *testing.T) {
	v, root := deepVFS(t)
	create(t, v, 2)
	create(t, v, 3)
	write(t, filepath.Join(root, rel(2), "a", "b", "c", "d", "file"), "xxxxxxxx")
	write(t, filepath.Join(root, rel(3), "small"), "xyz")
	if err := v.RefreshUsage(context.Background()); err != nil {
		t.Fatalf("RefreshUsage() = %v, want the deep vfolder skipped", err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".bai", "usage", "usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var u volume.Usage
	if err := json.Unmarshal(data, &u); err != nil {
		t.Fatal(err)
	}
	if got := u.Scopes["project:"+id(9).String()]; got != 3 {
		t.Errorf("usage of the scope = %d, want 3 (the deep vfolder is not counted)", got)
	}
}

func TestPurgeRemovesATreeOfAnyDepth(t *testing.T) {
	cases := map[string]int{"default limit": 0, "limit of two": 2}
	for name, depth := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := volume.InitManagement(root, -1); err != nil {
				t.Fatal(err)
			}
			v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid(), MaxDepth: depth})
			if err != nil {
				t.Fatal(err)
			}
			defer closeNow(v)
			create(t, v, 2)
			dir := filepath.Join(root, rel(2))
			for range 100 {
				dir = filepath.Join(dir, "d")
			}
			write(t, filepath.Join(dir, "file"), "x")
			write(t, filepath.Join(dir, "..", "side", "file"), "x")
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
				t.Fatalf("PurgeFolder() = %v", err)
			}
			if _, err := os.Lstat(filepath.Join(root, rel(2))); !os.IsNotExist(err) {
				t.Errorf("the vfolder remains: %v", err)
			}
		})
	}
}

func TestPurgeOfADirectoryWithMoreEntriesThanABatch(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	for i := range 600 {
		write(t, filepath.Join(top, fmt.Sprintf("f%d", i)), "x")
	}
	for i := range 300 {
		write(t, filepath.Join(top, fmt.Sprintf("d%d", i), "f"), "x")
	}
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestVFolderWithinTheDepthLimitIsServed(t *testing.T) {
	v, root := deepVFS(t)
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2), "a", "b", "file"), "x")
	if err := clone(v, 2, 3, 1); err != nil {
		t.Fatal(err)
	}
	if err := v.RefreshUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(3), Path: rel(3)}); err != nil {
		t.Fatal(err)
	}
}

func TestLockWorkerAllowsOneHolder(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	first, err := volume.LockWorker(root)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := volume.LockWorker(root); err == nil {
		closeNow(second)
		t.Fatal("a second LockWorker succeeded")
	}
	closeNow(first)
	again, err := volume.LockWorker(root)
	if err != nil {
		t.Fatalf("LockWorker() after the release = %v", err)
	}
	closeNow(again)
}

func TestWaitForAVFolderEndsWithTheContext(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once bool
	v, root := newVFS(t, func(string) {
		if !once {
			once = true
			close(entered)
			<-release
		}
	})
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2), "a"), "a")
	done := make(chan error, 1)
	go func() { done <- clone(v, 2, 3, 1) }()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := v.PurgeFolder(ctx, volume.Purge{VFolder: vf(3), Path: rel(3)})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("PurgeFolder() = %v, want the deadline", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("clone = %v", err)
	}
}
