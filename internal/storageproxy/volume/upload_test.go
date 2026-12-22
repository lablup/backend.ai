package volume_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func TestWorkerMakesTheStagingDirectoryAndTheUsageCountsIt(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(v)
	scope := storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: id(1)}
	made, err := v.CreateFolder(context.Background(), volume.Folder{Scope: scope, VFolder: vf(2)})
	if err != nil {
		t.Fatal(err)
	}
	// A scope of before, and one of the layout of main.
	main := uuid.UUID(id(3)).String()
	mainScope := main[:8] + main[9:13] + main[14:18] + main[19:23] + main[24:]
	old := filepath.Join("project", id(4).String())
	for _, d := range []string{old, mainScope} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	staging := filepath.Join(filepath.Dir(made), volume.StagingDir)
	if err := os.WriteFile(filepath.Join(root, staging, "part"), []byte("12345"), 0o664); err != nil {
		t.Fatal(err)
	}
	if err := v.RefreshUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{staging, filepath.Join(old, volume.StagingDir), filepath.Join(mainScope, volume.StagingDir)} {
		info, err := os.Lstat(filepath.Join(root, d))
		if err != nil {
			t.Fatal(err)
		}
		if _, gid := volume.Owner(info); info.Mode() != os.ModeDir|os.ModeSetgid|0o770 || int(gid) != os.Getgid() {
			t.Errorf("%s: %v gid %d", d, info.Mode(), gid)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, ".bai", "usage", "usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var usage volume.Usage
	if err := json.Unmarshal(data, &usage); err != nil {
		t.Fatal(err)
	}
	if got := usage.Scopes["user:"+id(1).String()]; got != 5 {
		t.Errorf("usage of the scope = %d, want the 5 bytes of the staging file", got)
	}
}

type uploadEnv struct {
	t       *testing.T
	root    string
	u       *volume.Uploads
	folder  string
	staging string
}

func newUploads(t *testing.T) uploadEnv {
	t.Helper()
	root := t.TempDir()
	scope := storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: id(1)}
	folder := filepath.Join(root, "user", id(1).String(), vf(2).String())
	staging := filepath.Join(root, "user", id(1).String(), volume.StagingDir)
	for _, d := range []string{folder, staging} {
		if err := os.MkdirAll(d, 0o775); err != nil {
			t.Fatal(err)
		}
	}
	var locks volume.UploadLocks
	u, err := volume.OpenUploads(volume.TreeSpec{VolumeRoot: root, Scope: scope, VFolder: vf(2)}, &locks)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = u.Close() })
	return uploadEnv{t: t, root: root, u: u, folder: folder, staging: staging}
}

func (e uploadEnv) create(length int64) string {
	e.t.Helper()
	upload, err := e.u.Create(volume.UploadInfo{Path: "f", Length: length})
	if err != nil {
		e.t.Fatal(err)
	}
	return upload
}

func (e uploadEnv) append(upload string, offset int64, body string) (int64, error) {
	e.t.Helper()
	got, over, err := e.u.Append(upload, volume.Chunk{Offset: offset, Body: strings.NewReader(body), Size: int64(len(body))})
	if over {
		e.t.Fatal("too large")
	}
	return got, err
}

func (e uploadEnv) offset(upload string) (int64, error) {
	e.t.Helper()
	info, err := e.u.Info(upload)
	if err != nil {
		return 0, err
	}
	return e.u.Offset(upload, info)
}

func (e uploadEnv) data(upload string) string {
	return filepath.Join(e.staging, vf(2).String()+"."+upload+".data")
}

func (e uploadEnv) published(want string) {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.folder, "f"))
	if err != nil || string(data) != want {
		e.t.Errorf("target = %q, %v, want %q", data, err, want)
	}
}

func TestAFailedWriteOrSyncKeepsNothingOfTheAppend(t *testing.T) {
	for name, fail := range map[string]func(*volume.Uploads){
		"write": func(u *volume.Uploads) { u.FailWrite(syscall.ENOSPC) },
		"sync":  func(u *volume.Uploads) { u.FailSync(syscall.EIO) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newUploads(t)
			upload := e.create(8)
			if _, err := e.append(upload, 0, "ab"); err != nil {
				t.Fatal(err)
			}
			fail(e.u)
			// The last bytes: a failure must not publish them.
			if _, err := e.append(upload, 2, "cdefgh"); err == nil {
				t.Fatal("no error")
			}
			if got, err := e.offset(upload); err != nil || got != 2 {
				t.Errorf("offset = %d, %v, want 2", got, err)
			}
			if _, err := os.Lstat(filepath.Join(e.folder, "f")); err == nil {
				t.Error("published")
			}
		})
	}
}

func TestAnUploadThatCannotBeTruncatedIsEnded(t *testing.T) {
	for name, unlinks := range map[string]bool{"info removed": true, "info stays": false} {
		t.Run(name, func(t *testing.T) {
			e := newUploads(t)
			upload := e.create(4)
			e.u.FailSync(syscall.EIO)
			e.u.FailTruncate(syscall.EIO)
			if !unlinks {
				e.u.FailUnlink(syscall.EIO)
			}
			if _, err := e.append(upload, 0, "abcd"); err == nil {
				t.Fatal("no error")
			}
			want := errcode.NotFound
			if !unlinks {
				want = errcode.Forbidden
			}
			_, err := e.offset(upload)
			// Root reads a file of mode 0.
			if kind, _ := errcode.KindOf(err); kind != want && (unlinks || os.Getuid() != 0) {
				t.Errorf("offset = %v, want %s", err, want)
			}
			if _, err := os.Lstat(filepath.Join(e.folder, "f")); err == nil {
				t.Error("published")
			}
		})
	}
}

func TestAFailedSyncAtThePublishEndsTheUpload(t *testing.T) {
	e := newUploads(t)
	upload := e.create(3)
	if err := os.WriteFile(e.data(upload), []byte("abc"), 0o664); err != nil {
		t.Fatal(err)
	}
	e.u.FailSync(syscall.EIO)
	if _, err := e.offset(upload); err == nil {
		t.Fatal("no error")
	}
	_, err := e.offset(upload)
	if kind, _ := errcode.KindOf(err); kind != errcode.NotFound {
		t.Errorf("offset = %v, want not found", err)
	}
	if _, err := os.Lstat(filepath.Join(e.folder, "f")); err == nil {
		t.Error("published")
	}
}

func TestTheDataStaysWhileTheInfoCannotBeRemoved(t *testing.T) {
	e := newUploads(t)
	upload := e.create(4)
	e.u.FailUnlink(syscall.EIO)
	if err := e.u.Terminate(upload); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Lstat(e.data(upload)); err != nil {
		t.Errorf("data file: %v", err)
	}
	if got, err := e.offset(upload); err != nil || got != 0 {
		t.Errorf("offset = %d, %v", got, err)
	}
}

func TestPublishWithoutAnExclusiveRename(t *testing.T) {
	e := newUploads(t)
	e.u.Tree().WithoutExclusiveRename()
	upload := e.create(3)
	if got, err := e.append(upload, 0, "abc"); err != nil || got != 3 {
		t.Fatalf("append = %d, %v", got, err)
	}
	e.published("abc")
	if _, err := os.Lstat(e.data(upload)); err == nil {
		t.Error("the data file stays")
	}
}

func TestPublishOfATargetThatIsALinkOfTheData(t *testing.T) {
	e := newUploads(t)
	upload := e.create(3)
	if err := os.WriteFile(e.data(upload), []byte("abc"), 0o664); err != nil {
		t.Fatal(err)
	}
	// linkat without the unlinkat that follows it.
	if err := os.Link(e.data(upload), filepath.Join(e.folder, "f")); err != nil {
		t.Fatal(err)
	}
	if got, err := e.offset(upload); err != nil || got != 3 {
		t.Fatalf("offset = %d, %v", got, err)
	}
	e.published("abc")
	if _, err := os.Lstat(e.data(upload)); err == nil {
		t.Error("the data file stays")
	}
}
