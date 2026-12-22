package volume_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	retention    = time.Hour
	sweepLockEnv = "SWEEP_TEST_LOCK"
)

// uploadFiles is a staging directory of a test and the files made in it.
type uploadFiles struct {
	t   *testing.T
	dir string
}

func staging(t *testing.T, root, scope string) uploadFiles {
	t.Helper()
	dir := filepath.Join(root, scope, volume.StagingDir)
	if err := os.MkdirAll(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	return uploadFiles{t: t, dir: dir}
}

// upload is the name of the files of the upload n of the vfolder, without the suffix.
func upload(vfolder, n byte) string {
	return fmt.Sprintf("%s.%032x", vf(vfolder), n)
}

// put makes files of the given age.
func (u uploadFiles) put(age time.Duration, names ...string) {
	u.t.Helper()
	for _, n := range names {
		write(u.t, filepath.Join(u.dir, n), "x")
		at := time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(u.dir, n), at, at); err != nil {
			u.t.Fatal(err)
		}
	}
}

func (u uploadFiles) names() []string {
	u.t.Helper()
	entries, err := os.ReadDir(u.dir)
	if err != nil {
		u.t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func (u uploadFiles) left(want ...string) {
	u.t.Helper()
	slices.Sort(want)
	if got := u.names(); !slices.Equal(got, want) && (len(got) > 0 || len(want) > 0) {
		u.t.Errorf("%s = %v, want %v", u.dir, got, want)
	}
}

func sweep(t *testing.T, v *volume.VFS, limit int) volume.UploadSweepResult {
	t.Helper()
	r, err := v.SweepUploads(context.Background(), volume.UploadSweep{Retention: retention, Limit: limit})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const old = 2 * retention

func userScope(n byte) string { return "user/" + id(n).String() }

func TestSweepDeletesExpiredUploadsOfBothLayouts(t *testing.T) {
	v, root := newVFS(t, nil)
	mainScope := strings.ReplaceAll(uuid.UUID(id(3)).String(), "-", "")
	for _, scope := range []string{userScope(1), "project/" + id(2).String(), mainScope} {
		s := staging(t, root, scope)
		a, done, data, tmp, fresh := upload(1, 1), upload(1, 2), upload(1, 3), upload(1, 4), upload(1, 5)
		s.put(old, a+".data", a+".info", done+".info", data+".data", ".tmp-"+tmp+".info")
		s.put(0, fresh+".data")
		// The age of an upload is the one of its data file.
		s.put(old, fresh+".info")
		unknown := []string{"other", upload(1, 6) + ".part", "x." + strings.Repeat("0", 32) + ".data"}
		s.put(old, unknown...)
		if r := sweep(t, v, 100); r.Failed != 0 {
			t.Fatal(r.FirstError)
		}
		s.left(append(unknown, fresh+".data", fresh+".info")...)
		if err := os.RemoveAll(s.dir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSweepCountsUnknownEntriesAndFollowsNoLink(t *testing.T) {
	v, root := newVFS(t, nil)
	s := staging(t, root, userScope(1))
	target := filepath.Join(root, "target")
	write(t, target, "keep")
	at := time.Now().Add(-old)
	if err := os.Chtimes(target, at, at); err != nil {
		t.Fatal(err)
	}
	link := upload(1, 1) + ".data"
	if err := os.Symlink(target, filepath.Join(s.dir, link)); err != nil {
		t.Fatal(err)
	}
	s.put(old, upload(1, 1)+".info", "other")
	// The staging directory of another scope is a link to a directory outside.
	outside := staging(t, root, "outside")
	outside.put(old, upload(1, 2)+".data")
	if err := os.MkdirAll(filepath.Join(root, userScope(2)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside.dir, filepath.Join(root, userScope(2), volume.StagingDir)); err != nil {
		t.Fatal(err)
	}
	r := sweep(t, v, 100)
	if r.Removed != 0 || r.Unknown != 2 || r.Failed != 1 {
		t.Errorf("result = %+v", r)
	}
	s.left(link, upload(1, 1)+".info", "other")
	outside.left(upload(1, 2) + ".data")
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Errorf("target = %q, %v", data, err)
	}
}

func TestSweepGoesOnAfterAFailedScope(t *testing.T) {
	v, root := newVFS(t, nil)
	write(t, filepath.Join(root, userScope(1), volume.StagingDir), "not a directory")
	s := staging(t, root, userScope(2))
	s.put(old, upload(1, 1)+".data")
	r := sweep(t, v, 100)
	if r.Removed != 1 || r.Failed != 1 || r.FirstError == nil {
		t.Errorf("result = %+v", r)
	}
	s.left()
	if info, err := os.Lstat(s.dir); err != nil || info.Mode().Type() != fs.ModeDir {
		t.Errorf("the staging directory: %v %v", info, err)
	}
}

func TestSweepDeletesAtMostItsLimit(t *testing.T) {
	v, root := newVFS(t, nil)
	s := staging(t, root, userScope(1))
	for n := range byte(5) {
		s.put(old, upload(1, n)+".data", upload(1, n)+".info")
	}
	for _, want := range []int{2, 2, 1, 0} {
		if r := sweep(t, v, 2); r.Removed != want {
			t.Errorf("removed = %d, want %d", r.Removed, want)
		}
	}
	s.left()
}

func TestSweepKeepsAnUploadContinuedBeforeItsLock(t *testing.T) {
	v, root := newVFS(t, nil)
	s := staging(t, root, userScope(1))
	a := upload(1, 1)
	s.put(old, a+".data", a+".info")
	v.SetBeforeSweepLock(func(string) { s.put(0, a+".data") })
	if r := sweep(t, v, 100); r.Removed != 0 || r.Failed != 0 {
		t.Errorf("result = %+v", r)
	}
	s.left(a+".data", a+".info")
}

// TestHoldSweepLock is the other process of TestSweepKeepsAHeldUpload: it holds the fcntl lock of a
// file until its input ends.
func TestHoldSweepLock(t *testing.T) {
	name := os.Getenv(sweepLockEnv)
	if name == "" {
		t.Skip("runs as a subprocess")
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: syscall.F_WRLCK}); err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("locked\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// holdLock holds the lock of the file in another process until the test ends.
func holdLock(t *testing.T, name string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestHoldSweepLock$")
	cmd.Env = append(os.Environ(), sweepLockEnv+"="+name)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatal(line, err)
	}
}

func TestSweepKeepsAHeldUploadAndPurgeDeletesIt(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	s := staging(t, root, filepath.Dir(rel(2)))
	a := upload(2, 1)
	s.put(old, a+".data", a+".info")
	holdLock(t, filepath.Join(s.dir, a+".data"))
	if r := sweep(t, v, 100); r.Removed != 0 || r.Failed != 0 {
		t.Errorf("result = %+v", r)
	}
	s.left(a+".data", a+".info")
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatal(err)
	}
	s.left()
}

func TestTwoSweepsAtOnce(t *testing.T) {
	v, root := newVFS(t, nil)
	other, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(other)
	s := staging(t, root, userScope(1))
	for n := range byte(50) {
		s.put(old, upload(1, n)+".data", upload(1, n)+".info")
	}
	fresh := upload(2, 1) + ".data"
	s.put(0, fresh)
	var wg sync.WaitGroup
	for _, x := range []*volume.VFS{v, other} {
		wg.Go(func() {
			r, err := x.SweepUploads(context.Background(), volume.UploadSweep{Retention: retention, Limit: 1000})
			if err != nil || r.Failed != 0 {
				t.Error(err, r.FirstError)
			}
		})
	}
	wg.Wait()
	s.left(fresh)
}

func TestPurgeDeletesTheUploadsOfItsVFolderAlone(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	create(t, v, 3)
	s := staging(t, root, filepath.Dir(rel(2)))
	a, other := upload(2, 1), upload(3, 1)
	s.put(0, a+".data", a+".info", ".tmp-"+a+".info", upload(2, 2)+".info", upload(2, 3)+".data",
		other+".data", other+".info")
	for range 2 {
		if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
			t.Fatal(err)
		}
		s.left(other+".data", other+".info")
		// A purge that was cut short after the vfolder was removed runs again.
		s.put(0, a+".data")
	}
}

// purgingBody is a body of an append that runs purge before it gives its bytes.
type purgingBody struct {
	purge func()
	rest  io.Reader
}

func (b *purgingBody) Read(p []byte) (int, error) {
	if b.purge != nil {
		b.purge()
		b.purge = nil
	}
	return b.rest.Read(p)
}

func TestAnUploadBeingReceivedCannotBringBackAPurgedVFolder(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	s := staging(t, root, filepath.Dir(rel(2)))
	var locks volume.UploadLocks
	u, err := volume.OpenUploads(volume.TreeSpec{
		VolumeRoot: root, Scope: storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeProject, ID: id(9)}, VFolder: vf(2),
	}, &locks)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(u)
	made, err := u.Create(volume.UploadInfo{Path: "f", Length: 3})
	if err != nil {
		t.Fatal(err)
	}
	body := &purgingBody{rest: strings.NewReader("abc"), purge: func() {
		if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
			t.Error(err)
		}
	}}
	if _, _, err := u.Append(made, volume.Chunk{Body: body, Size: 3}); err == nil {
		t.Error("the append of a purged vfolder succeeds")
	}
	if _, err := os.Lstat(filepath.Join(root, rel(2))); err == nil {
		t.Error("the vfolder is back")
	}
	s.left()
}

// A purge that runs before the creation makes its files, or while the info file is written.
func TestACreationDuringAPurgeLeavesNothing(t *testing.T) {
	for name, whileWritten := range map[string]bool{"before the files": false, "while the info file is written": true} {
		t.Run(name, func(t *testing.T) {
			v, root := newVFS(t, nil)
			create(t, v, 2)
			s := staging(t, root, filepath.Dir(rel(2)))
			var locks volume.UploadLocks
			u, err := volume.OpenUploads(volume.TreeSpec{
				VolumeRoot: root, Scope: storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeProject, ID: id(9)}, VFolder: vf(2),
			}, &locks)
			if err != nil {
				t.Fatal(err)
			}
			defer closeNow(u)
			purge := sync.OnceFunc(func() {
				if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
					t.Error(err)
				}
			})
			if whileWritten {
				u.OnSync(purge)
			} else {
				purge()
			}
			_, err = u.Create(volume.UploadInfo{Path: "f", Length: 3})
			if kind, _ := errcode.KindOf(err); kind != errcode.NotFound {
				t.Errorf("create = %v, want not found", err)
			}
			s.left()
		})
	}
}

func TestSweepDeletesAnExpiredDataFileItCannotOpen(t *testing.T) {
	v, root := newVFS(t, nil)
	s := staging(t, root, userScope(1))
	cut, damaged, fresh, normal := upload(1, 1), upload(1, 2), upload(1, 3), upload(1, 4)
	s.put(old, cut+".data", damaged+".data", damaged+".info", normal+".data")
	s.put(0, fresh+".data")
	// The owner cannot open these for writing. The last one has the group bits of an upload that is
	// being received.
	for name, mode := range map[string]os.FileMode{cut: 0o400, damaged: 0, fresh: 0, normal: 0o464} {
		if err := os.Chmod(filepath.Join(s.dir, name+".data"), mode); err != nil {
			t.Fatal(err)
		}
	}
	r := sweep(t, v, 100)
	if os.Getuid() == 0 {
		return // Root opens a file of any mode.
	}
	if r.Removed != 2 || r.Failed != 1 {
		t.Errorf("result = %+v", r)
	}
	s.left(fresh+".data", normal+".data")
}

func TestACompleteUploadIsKeptFromItsPublish(t *testing.T) {
	e := newUploads(t)
	made := e.create(3)
	at := time.Now().Add(-old)
	info := filepath.Join(e.staging, vf(2).String()+"."+made+".info")
	if err := os.Chtimes(info, at, at); err != nil {
		t.Fatal(err)
	}
	if _, err := e.append(made, 0, "abc"); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: e.root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(v)
	// A sweep right after the publish.
	if r := sweep(t, v, 100); r.Removed != 0 || r.Failed != 0 {
		t.Errorf("sweep = %+v", r)
	}
	if got, err := e.offset(made); err != nil || got != 3 {
		t.Errorf("offset = %d, %v", got, err)
	}
}
