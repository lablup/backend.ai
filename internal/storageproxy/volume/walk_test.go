package volume_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	return deepVFSWithLog(t, nil)
}

func deepVFSWithLog(t *testing.T, log *slog.Logger) (*volume.VFS, string) {
	t.Helper()
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid(), MaxDepth: 2, Log: log})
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

func TestUsageCountsAVFolderThatIsTooDeepUpToTheLimit(t *testing.T) {
	var logs bytes.Buffer
	v, root := deepVFSWithLog(t, slog.New(slog.NewTextHandler(&logs, nil)))
	create(t, v, 2)
	create(t, v, 3)
	write(t, filepath.Join(root, rel(2), "a", "b", "c", "d", "file"), "xxxxxxxx")
	write(t, filepath.Join(root, rel(2), "top"), "12345")
	write(t, filepath.Join(root, rel(3), "small"), "xyz")
	for range 2 {
		if err := v.RefreshUsage(context.Background()); err != nil {
			t.Fatalf("RefreshUsage() = %v, want the deep vfolder counted up to the limit", err)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, ".bai", "usage", "usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var u volume.Usage
	if err := json.Unmarshal(data, &u); err != nil {
		t.Fatal(err)
	}
	// The small vfolder is 3 bytes. The deep one adds what was counted before the walk reached the
	// limit: at most the 5 bytes of its top file, never the 8 bytes below the limit.
	if got := u.Scopes["project:"+id(9).String()]; got < 3 || got > 3+5 {
		t.Errorf("usage of the scope = %d, want 3 to 8", got)
	}
	if got := strings.Count(logs.String(), "deeper than the limit"); got != 1 {
		t.Errorf("%d warnings for the deep vfolder over two refreshes, want 1: %s", got, logs.String())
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
			outside := t.TempDir()
			write(t, filepath.Join(outside, "keep"), "keep")
			if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
				t.Fatalf("PurgeFolder() = %v", err)
			}
			if _, err := os.Lstat(filepath.Join(root, rel(2))); !os.IsNotExist(err) {
				t.Errorf("the vfolder remains: %v", err)
			}
			if got, err := os.ReadFile(filepath.Join(outside, "keep")); err != nil || string(got) != "keep" {
				t.Errorf("the target of a link was changed: %q (%v)", got, err)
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

// countdown is a context that reports Canceled from its n+1th call of Err.
type countdown struct {
	context.Context
	left  atomic.Int32
	calls atomic.Int32
}

func (c *countdown) Err() error {
	c.calls.Add(1)
	if c.left.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

func TestPurgeStopsBetweenBatchesWhenTheContextEnds(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	const files = 3000
	for i := range files {
		write(t, filepath.Join(top, fmt.Sprintf("f%d", i)), "x")
	}
	ctx := &countdown{Context: context.Background()}
	ctx.left.Store(3)
	err := v.PurgeFolder(ctx, volume.Purge{VFolder: vf(2), Path: rel(2)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("PurgeFolder() = %v, want context.Canceled", err)
	}
	if calls := ctx.calls.Load(); calls > 6 {
		t.Errorf("Err was called %d times, the purge did not stop at the first cancelled batch", calls)
	}
	entries, err := os.ReadDir(top)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 || len(entries) >= files {
		t.Errorf("%d entries remain, want some removed and some left", len(entries))
	}
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("the next purge: %v", err)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestPurgeOfADeepTreeIsLinearInTheDepth(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	// Nest by moving the tree one level down at a time: no path of the test is long.
	tree, err := os.OpenRoot(top)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(tree)
	const levels = 2000
	if err := tree.Mkdir("t0", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := tree.WriteFile("t0/file", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= levels; i++ {
		if err := tree.Mkdir(fmt.Sprintf("t%d", i), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := tree.Rename(fmt.Sprintf("t%d", i-1), fmt.Sprintf("t%d/d", i)); err != nil {
			t.Fatal(err)
		}
	}
	var reads atomic.Int64
	v.SetBeforeRead(func(string) { reads.Add(1) })
	started := time.Now()
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("PurgeFolder() = %v", err)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("the purge of %d levels took %s", levels, took)
	}
	if got, limit := reads.Load(), int64(4*levels+100); got > limit {
		t.Errorf("%d reads of directories for %d levels, want at most %d", got, levels, limit)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestPurgeDoesNotFollowADirectorySwappedForALink(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	write(t, filepath.Join(top, "a", "b", "file"), "x")
	outside := t.TempDir()
	write(t, filepath.Join(outside, "keep"), "keep")
	swapped := false
	v.SetBeforeDetach(func(p string) {
		if p != "a/b" {
			return
		}
		swapped = true
		if err := os.RemoveAll(filepath.Join(top, "a", "b")); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(outside, filepath.Join(top, "a", "b")); err != nil {
			t.Error(err)
		}
	})
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("PurgeFolder() = %v", err)
	}
	if !swapped {
		t.Fatal("the hook did not run")
	}
	if got, err := os.ReadFile(filepath.Join(outside, "keep")); err != nil || string(got) != "keep" {
		t.Errorf("the directory the link points to was changed: %q (%v)", got, err)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestPurgeOfAWideTreeIsLinearInTheEntries(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	wide := filepath.Join(top, "w")
	if err := os.Mkdir(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	const n = 20000
	for i := range n {
		if err := os.Mkdir(filepath.Join(wide, fmt.Sprintf("d%d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wide, fmt.Sprintf("f%d", i)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var reads atomic.Int64
	v.SetBeforeRead(func(string) { reads.Add(1) })
	started := time.Now()
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("PurgeFolder() = %v", err)
	}
	if took := time.Since(started); took > time.Minute {
		t.Errorf("the purge of %d directories and %d files took %s", n, n, took)
	}
	// A directory takes two reads (its entries, then the end) and a batch holds 256 entries.
	if got, limit := reads.Load(), int64(3*n+2*(2*n)/256+100); got > limit {
		t.Errorf("%d reads of directories for %d directories and %d files, want at most %d", got, n, n, limit)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestACancelledPurgeLeavesPurgeDirectoriesThatTheNextPurgeRemoves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := canceller{cancel: cancel}
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	write(t, filepath.Join(top, "a", "b", "c", "file"), "x")
	v.SetBeforeDetach(func(p string) {
		if p == "a/b" {
			stop.cancel()
		}
	})
	err := v.PurgeFolder(ctx, volume.Purge{VFolder: vf(2), Path: rel(2)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("PurgeFolder() = %v, want context.Canceled", err)
	}
	entries, err := os.ReadDir(top)
	if err != nil {
		t.Fatal(err)
	}
	left := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".purge-") {
			left++
		}
	}
	if left == 0 {
		t.Fatalf("no .purge-* directory is left after the cancel: %v", entries)
	}
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("the next purge: %v", err)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestPurgeEmptiesADirectoryThatCannotBeMovedInPlace(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root moves a directory it cannot write to")
	}
	v, root := newVFS(t, nil)
	create(t, v, 2)
	top := filepath.Join(root, rel(2))
	stuck := filepath.Join(top, "a", "s")
	write(t, filepath.Join(top, "a", "file"), "x")
	if err := os.MkdirAll(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(top, "b", "file"), "x")
	if err := os.Chmod(stuck, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o755) })
	var reads []string
	v.SetBeforeRead(func(dir string) { reads = append(reads, dir) })
	var detached []string
	v.SetBeforeDetach(func(p string) { detached = append(detached, p) })
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatalf("PurgeFolder() = %v", err)
	}
	if _, err := os.Lstat(top); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
	if len(detached) != 1 || detached[0] != "a/s" {
		t.Errorf("the purge tried to move %v, want only a/s", detached)
	}
	// The parent is read first (its entries, then the end of the list), then the empty stuck
	// directory in place (one read), then the parent once more, now empty (one read), and removed.
	var order []string
	for _, d := range reads {
		if d == "a" || d == "a/s" {
			order = append(order, d)
		}
	}
	want := []string{"a", "a", "a/s", "a"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Errorf("reads of a and a/s = %v, want %v", order, want)
	}
}
