package executor_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/executor"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const volumeName = "vol1"

func id(n byte) uuid.UUID {
	return uuid.UUID{0, 0, 0, 0, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, n}
}

func key(t *testing.T, version int, fill byte) storageproxy.Key {
	t.Helper()
	k, err := storageproxy.NewKey(version, bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type env struct {
	t     *testing.T
	root  string
	exec  *executor.Executor
	key   storageproxy.Key
	now   time.Time
	clock *time.Time

	// The Executor clock reads crossTo from its crossAt-th reading on (0 for never): a clock that
	// passes a time between two readings of one run.
	calls, crossAt int
	crossTo        time.Time
}

// newEnv makes a temp volume and the Executor of it with a fixed clock.
func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{t: t, root: root, key: key(t, 1, 'a'), now: time.Unix(1_800_000_000, 0)}
	clock := e.now
	e.clock = &clock
	backend, err := volume.NewVFS(volume.VFSOptions{Name: volumeName, Root: root, DataGID: os.Getgid(), Now: func() time.Time { return *e.clock }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = backend.Close() })
	x, err := executor.New(executor.Options{
		StorageProxyID: id(1),
		Volume:         volume.Location{Name: volumeName, Root: root},
		Backend:        backend,
		Keys:           []storageproxy.Key{e.key},
		APIUID:         -1,
		APIGID:         -1,
		Retention:      48 * time.Hour,
		Now: func() time.Time {
			e.calls++
			if e.crossAt > 0 && e.calls >= e.crossAt {
				return e.crossTo
			}
			return *e.clock
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Init(); err != nil {
		t.Fatal(err)
	}
	e.exec = x
	return e
}

func (e *env) dir(name string) *os.Root {
	e.t.Helper()
	r, err := volume.OpenDir(e.root, name)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = r.Close() })
	return r
}

// submit signs the request with the key and leaves it as the request file, as the api does.
func (e *env) submit(k storageproxy.Key, r storageproxy.Request) string {
	e.t.Helper()
	if r.StorageProxyID == uuid.Nil {
		r.StorageProxyID = id(1)
	}
	if r.Volume == "" {
		r.Volume = volumeName
	}
	if r.ExpiresAt == 0 {
		r.ExpiresAt = e.now.Add(30 * time.Minute).Unix()
	}
	signed, err := storageproxy.Sign(k, r)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.put(signed)
}

func (e *env) put(s storageproxy.SignedRequest) string {
	e.t.Helper()
	data, err := s.Encode()
	if err != nil {
		e.t.Fatal(err)
	}
	name := storageproxy.FileName(s.OperationID, s.Attempt)
	if _, err := volume.PublishExclusive(e.dir(volume.RequestsDir), name, data); err != nil {
		e.t.Fatal(err)
	}
	return name
}

func (e *env) run() {
	e.t.Helper()
	if err := e.exec.RunOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// state reads the state file of a request, verified as the Manager worker does. It is nil when
// there is no state file.
func (e *env) state(name string) *storageproxy.OperationState {
	e.t.Helper()
	fid, err := storageproxy.ParseFileName(name)
	if err != nil {
		e.t.Fatal(err)
	}
	f, err := volume.ReadFile(e.dir(volume.StateDir), name, 1<<16)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		e.t.Fatal(err)
	}
	v, err := storageproxy.NewVerifier([]storageproxy.Key{e.key}, storageproxy.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	s, err := v.VerifyState(f.Data, storageproxy.ExpectedState{FileID: fid, StorageProxyID: id(1), Volume: volumeName})
	if err != nil {
		e.t.Fatalf("state %s: %v", name, err)
	}
	return &s
}

func (e *env) mustState(name string, want storageproxy.State) storageproxy.OperationState {
	e.t.Helper()
	s := e.state(name)
	if s == nil {
		e.t.Fatalf("no state file for %s", name)
	}
	if s.State != want {
		e.t.Fatalf("state of %s = %s (%s: %s), want %s", name, s.State, s.ErrorCode, s.Message, want)
	}
	return *s
}

func vfID(n byte) entity.VFolderID { return entity.NewID[entity.VFolderKind](id(n)) }

func createReq(n byte, attempt int) storageproxy.Request {
	return storageproxy.Request{
		OperationID:  "create_folder:" + id(n).String(),
		Operation:    storageproxy.OperationCreateFolder,
		Attempt:      attempt,
		VFolderID:    vfID(n),
		QuotaScopeID: "project:" + id(9).String(),
		RequesterUID: uint32(os.Getuid()),
	}
}

func purgeReq(n byte, path string) storageproxy.Request {
	return storageproxy.Request{
		OperationID: "purge_folder:" + id(n).String(),
		Operation:   storageproxy.OperationPurgeFolder,
		Attempt:     1,
		VFolderID:   vfID(n),
		Path:        path,
	}
}

func folderPath(n byte) string {
	return "project/" + id(9).String() + "/" + id(n).String()
}

func TestCreateFolderSetsOwnerGroupAndMode(t *testing.T) {
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	e.run()
	s := e.mustState(name, storageproxy.StateSucceeded)
	if s.RelativePath != folderPath(2) {
		t.Fatalf("relative path = %q, want %q", s.RelativePath, folderPath(2))
	}
	info, err := os.Lstat(filepath.Join(e.root, s.RelativePath))
	if err != nil {
		t.Fatal(err)
	}
	if want := os.ModeDir | os.ModeSetgid | 0o775; info.Mode() != want {
		t.Errorf("mode = %v, want %v", info.Mode(), want)
	}
	uid, gid := volume.Owner(info)
	if int(uid) != os.Getuid() || int(gid) != os.Getgid() {
		t.Errorf("owner = %d:%d, want %d:%d", uid, gid, os.Getuid(), os.Getgid())
	}
	parent, err := os.Lstat(filepath.Join(e.root, "project", id(9).String()))
	if err != nil {
		t.Fatal(err)
	}
	if parent.Mode().Perm() != 0o755 {
		t.Errorf("parent mode = %v, want 0755", parent.Mode().Perm())
	}
	if s := e.state(name); s == nil || s.StorageProxyID != id(1) || s.Volume != volumeName {
		t.Errorf("state = %+v", s)
	}
}

func TestChownToAnotherGroupAsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("setting another group needs root")
	}
	root := t.TempDir()
	const dataGID = 4242
	backend, err := volume.NewVFS(volume.VFSOptions{Name: volumeName, Root: root, DataGID: dataGID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = backend.Close() }()
	rel, err := backend.CreateFolder(context.Background(), volume.Folder{
		Scope:   storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeProject, ID: id(9)},
		VFolder: vfID(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	if _, gid := volume.Owner(info); gid != dataGID {
		t.Errorf("gid = %d, want %d", gid, dataGID)
	}
}

func TestCreateFolderIsIdempotent(t *testing.T) {
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(name, storageproxy.StateSucceeded)
	// The same file again, and a new attempt of the same operation.
	e.run()
	second := e.submit(e.key, createReq(2, 2))
	e.run()
	s := e.mustState(second, storageproxy.StateSucceeded)
	if s.RelativePath != folderPath(2) {
		t.Errorf("relative path of attempt 2 = %q", s.RelativePath)
	}
	entries, err := os.ReadDir(filepath.Join(e.root, "project", id(9).String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("%d directories in the quota scope, want 1 and the staging directory", len(entries))
	}
}

func TestRequestWithStateIsNotRun(t *testing.T) {
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(name, storageproxy.StateSucceeded)
	if err := os.RemoveAll(filepath.Join(e.root, folderPath(2))); err != nil {
		t.Fatal(err)
	}
	e.run()
	if _, err := os.Lstat(filepath.Join(e.root, folderPath(2))); !os.IsNotExist(err) {
		t.Errorf("a request with a state file ran again: %v", err)
	}
}

func TestPurgeFolderDeletesTheFolderAndItsUserDirectories(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	user := e.submit(e.key, createUserDir(2, 5, 1))
	// The requests run in the order of their names: the vfolder first.
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	e.mustState(user, storageproxy.StateSucceeded)
	if err := os.WriteFile(filepath.Join(e.root, folderPath(2), "f"), []byte("data"), 0o664); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(e.root, folderPath(2)+".users", id(5).String()))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("user directory mode = %v, want 0700", info.Mode().Perm())
	}
	purge := e.submit(e.key, purgeReq(2, folderPath(2)))
	e.run()
	e.mustState(purge, storageproxy.StateSucceeded)
	for _, p := range []string{folderPath(2), folderPath(2) + ".users"} {
		if _, err := os.Lstat(filepath.Join(e.root, p)); !os.IsNotExist(err) {
			t.Errorf("%s remains: %v", p, err)
		}
	}
	// The purge of a vfolder that is gone is a success too.
	again := purgeReq(2, folderPath(2))
	again.Attempt = 2
	name := e.submit(e.key, again)
	e.run()
	e.mustState(name, storageproxy.StateSucceeded)
}

func createUserDir(vf, user byte, attempt int) storageproxy.Request {
	return storageproxy.Request{
		OperationID:  "create_user_directory:" + id(vf).String() + ":" + id(user).String(),
		Operation:    storageproxy.OperationCreateUserDirectory,
		Attempt:      attempt,
		VFolderID:    vfID(vf),
		QuotaScopeID: "project:" + id(9).String(),
		Path:         folderPath(vf) + ".users/" + id(user).String(),
		RequesterUID: uint32(os.Getuid()),
	}
}

func TestPurgeRefusesAPathThatIsNotAVFolder(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	// The quota scope directory is not the vfolder of the request.
	name := e.submit(e.key, purgeReq(2, "project/"+id(9).String()))
	e.run()
	s := e.mustState(name, storageproxy.StateFailed)
	if s.ErrorCode != storageproxy.CodeInvalidPath {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeInvalidPath)
	}
	if _, err := os.Lstat(filepath.Join(e.root, folderPath(2))); err != nil {
		t.Errorf("the vfolder was deleted: %v", err)
	}
}

func TestUserDirectoryOwnerMismatchFails(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	first := e.submit(e.key, createUserDir(2, 5, 1))
	e.run()
	e.mustState(first, storageproxy.StateSucceeded)
	// A directory of the user that exists with the mode changed is fixed.
	path := filepath.Join(e.root, folderPath(2)+".users", id(5).String())
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	fixed := e.submit(e.key, createUserDir(2, 5, 2))
	e.run()
	e.mustState(fixed, storageproxy.StateSucceeded)
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("mode after the check = %v (%v), want 0700", info, err)
	}
	// The same user directory requested for another uid is an owner mismatch.
	other := createUserDir(2, 5, 3)
	other.RequesterUID = uint32(os.Getuid()) + 1
	name := e.submit(e.key, other)
	e.run()
	s := e.mustState(name, storageproxy.StateFailed)
	if s.ErrorCode != storageproxy.CodeOwnerMismatch {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeOwnerMismatch)
	}
}

func TestCloneFolderCopiesTheTree(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	src := filepath.Join(e.root, folderPath(2))
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	clone := createReq(3, 1)
	clone.OperationID = "clone_folder:" + id(3).String()
	clone.Operation = storageproxy.OperationCloneFolder
	clone.VFolderID = vfID(3)
	clone.CloneSource = folderPath(2)
	name := e.submit(e.key, clone)
	e.run()
	s := e.mustState(name, storageproxy.StateSucceeded)
	if s.RelativePath != folderPath(3) {
		t.Fatalf("relative path = %q, want %q", s.RelativePath, folderPath(3))
	}
	got, err := os.ReadFile(filepath.Join(e.root, folderPath(3), "sub", "a.txt"))
	if err != nil || string(got) != "hello" {
		t.Errorf("copied file = %q (%v)", got, err)
	}
	if _, err := os.Lstat(filepath.Join(e.root, folderPath(3)+".partial")); !os.IsNotExist(err) {
		t.Errorf("the temporary copy remains: %v", err)
	}
	// A source that does not exist fails with its own code.
	missing := clone
	missing.OperationID = "clone_folder:" + id(4).String()
	missing.VFolderID = vfID(4)
	missing.CloneSource = folderPath(7)
	bad := e.submit(e.key, missing)
	e.run()
	if f := e.mustState(bad, storageproxy.StateFailed); f.ErrorCode != storageproxy.CodeSourceNotFound {
		t.Errorf("error code = %q, want %q", f.ErrorCode, storageproxy.CodeSourceNotFound)
	}
}

func TestRequestWithABadHMACIsNotRun(t *testing.T) {
	e := newEnv(t)
	signed, err := storageproxy.Sign(e.key, withDefaults(e, createReq(2, 1)))
	if err != nil {
		t.Fatal(err)
	}
	flipped := []byte(signed.HMAC)
	if flipped[0] == '0' {
		flipped[0] = '1'
	} else {
		flipped[0] = '0'
	}
	signed.HMAC = string(flipped)
	name := e.put(signed)
	e.run()
	s := e.mustState(name, storageproxy.StateFailed)
	if s.ErrorCode != storageproxy.CodeBadSignature {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeBadSignature)
	}
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("a request with a wrong HMAC was run: %v", err)
	}
}

func withDefaults(e *env, r storageproxy.Request) storageproxy.Request {
	r.StorageProxyID = id(1)
	r.Volume = volumeName
	r.ExpiresAt = e.now.Add(30 * time.Minute).Unix()
	return r
}

func TestRequestOfAnotherKeyIsNotRun(t *testing.T) {
	e := newEnv(t)
	// A key version the worker does not hold.
	name := e.submit(key(t, 2, 'b'), createReq(2, 1))
	e.run()
	if s := e.mustState(name, storageproxy.StateFailed); s.ErrorCode != storageproxy.CodeUnknownKeyVersion {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeUnknownKeyVersion)
	}
	// The same version with another secret.
	forged := e.submit(key(t, 1, 'c'), createReq(3, 1))
	e.run()
	if s := e.mustState(forged, storageproxy.StateFailed); s.ErrorCode != storageproxy.CodeBadSignature {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeBadSignature)
	}
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("a request of another key was run: %v", err)
	}
}

func TestRequestForAnotherTargetIsNotRun(t *testing.T) {
	e := newEnv(t)
	other := createReq(2, 1)
	other.StorageProxyID = id(7)
	name := e.submit(e.key, other)
	elsewhere := createReq(3, 1)
	elsewhere.Volume = "vol2"
	second := e.submit(e.key, elsewhere)
	e.run()
	if s := e.mustState(name, storageproxy.StateFailed); s.ErrorCode != storageproxy.CodeTargetMismatch {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeTargetMismatch)
	}
	if s := e.mustState(second, storageproxy.StateFailed); s.ErrorCode != storageproxy.CodeVolumeMismatch {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeVolumeMismatch)
	}
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("a request for another target was run: %v", err)
	}
}

func TestExpiredRequestIsDeleted(t *testing.T) {
	e := newEnv(t)
	r := createReq(2, 1)
	r.ExpiresAt = e.now.Add(time.Minute).Unix()
	name := e.submit(e.key, r)
	*e.clock = e.now.Add(2 * time.Minute)
	e.run()
	if _, err := os.Lstat(filepath.Join(e.root, ".bai", "requests", name)); !os.IsNotExist(err) {
		t.Errorf("the expired request remains: %v", err)
	}
	if s := e.state(name); s != nil {
		t.Errorf("an expired request has a state: %+v", s)
	}
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("an expired request was run: %v", err)
	}
}

func TestRequestThatExpiresBetweenTheVerificationAndTheClaimIsNotRun(t *testing.T) {
	e := newEnv(t)
	r := createReq(2, 1)
	r.ExpiresAt = e.now.Add(time.Minute).Unix()
	name := e.submit(e.key, r)
	// The first reading of the clock is the verification: the request is valid then. The next one,
	// after the claim, is past the expiry.
	e.calls, e.crossAt, e.crossTo = 0, 2, e.now.Add(2*time.Minute)
	e.run()
	s := e.mustState(name, storageproxy.StateFailed)
	if s.ErrorCode != storageproxy.CodeExpired {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeExpired)
	}
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("a request that expired after its verification was run: %v", err)
	}
	// The state is final: the request is not claimed again.
	e.crossAt = 0
	e.run()
	if again := e.mustState(name, storageproxy.StateFailed); again.ErrorCode != storageproxy.CodeExpired {
		t.Errorf("state after another run = %+v, want it kept", again)
	}
}

func TestRequestFileThatIsNotARequestIsLeft(t *testing.T) {
	e := newEnv(t)
	good := e.submit(e.key, createReq(2, 1))
	// A file under the name of another operation.
	signed, err := storageproxy.Sign(e.key, withDefaults(e, createReq(3, 1)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := signed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	wrong := storageproxy.FileName("create_folder:"+id(4).String(), 1)
	if _, err := volume.PublishExclusive(e.dir(volume.RequestsDir), wrong, data); err != nil {
		t.Fatal(err)
	}
	junk := storageproxy.FileName("purge_folder:"+id(5).String(), 1)
	if _, err := volume.PublishExclusive(e.dir(volume.RequestsDir), junk, []byte("{")); err != nil {
		t.Fatal(err)
	}
	e.run()
	e.mustState(good, storageproxy.StateSucceeded)
	for _, n := range []string{wrong, junk} {
		if s := e.state(n); s != nil {
			t.Errorf("%s has a state: %+v", n, s)
		}
	}
}

func TestOnlyTheLatestUsageRefreshRuns(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	if err := os.WriteFile(filepath.Join(e.root, folderPath(2), "f"), bytes.Repeat([]byte{'x'}, 100), 0o664); err != nil {
		t.Fatal(err)
	}
	refresh := func(stamp string) string {
		return e.submit(e.key, storageproxy.Request{
			OperationID: "refresh_usage:" + volumeName + ":" + stamp,
			Operation:   storageproxy.OperationRefreshUsage,
			Attempt:     1,
		})
	}
	older := refresh("2027-01-15T08:00:00Z")
	latest := refresh("2027-01-15T08:05:00Z")
	e.run()
	if s := e.mustState(older, storageproxy.StateFailed); s.ErrorCode != storageproxy.CodeSuperseded {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeSuperseded)
	}
	e.mustState(latest, storageproxy.StateSucceeded)
	usage := e.usage()
	if got := usage.Scopes["project:"+id(9).String()]; got != 100 {
		t.Errorf("usage of the scope = %d, want 100: %v", got, usage.Scopes)
	}
}

// usage reads the usage file, verified as the Manager worker does.
func (e *env) usage() storageproxy.Usage {
	e.t.Helper()
	f, err := volume.ReadFile(e.dir(volume.UsageDir), storageproxy.UsageFileName, storageproxy.MaxUsageSize)
	if err != nil {
		e.t.Fatal(err)
	}
	v, err := storageproxy.NewVerifier([]storageproxy.Key{e.key}, storageproxy.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	u, err := v.VerifyUsage(f.Data, storageproxy.ExpectedUsage{StorageProxyID: id(1), Volume: volumeName})
	if err != nil {
		e.t.Fatalf("usage file %s: %v", f.Data, err)
	}
	return u
}

func TestUsageLeavesOutADirectoryThatIsNotAQuotaScope(t *testing.T) {
	e := newEnv(t)
	create := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(create, storageproxy.StateSucceeded)
	if err := os.MkdirAll(filepath.Join(e.root, "project", "lost+found"), 0o755); err != nil {
		t.Fatal(err)
	}
	refresh := e.submit(e.key, storageproxy.Request{
		OperationID: "refresh_usage:" + volumeName + ":2027-01-15T08:00:00Z", Operation: storageproxy.OperationRefreshUsage, Attempt: 1,
	})
	e.run()
	e.mustState(refresh, storageproxy.StateSucceeded)
	if got := e.usage().Scopes; len(got) != 1 {
		t.Errorf("scopes = %v, want the project scope alone", got)
	}
}

func TestCleanupDeletesOldFilesRequestFirst(t *testing.T) {
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(name, storageproxy.StateSucceeded)
	// The files have the modification time of the real clock.
	written := time.Now()
	*e.clock = written
	if err := e.exec.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if e.state(name) == nil {
		t.Fatal("a state file was deleted before the retention")
	}
	*e.clock = written.Add(49 * time.Hour)
	if err := e.exec.Cleanup(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{volume.RequestsDir, volume.StateDir} {
		if _, err := os.Lstat(filepath.Join(e.root, ".bai", d, name)); !os.IsNotExist(err) {
			t.Errorf("%s/%s remains: %v", d, name, err)
		}
	}
}

func TestHeartbeatIsWritten(t *testing.T) {
	e := newEnv(t)
	if err := e.exec.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	mgmt, err := volume.OpenManagement(e.root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mgmt.Close() }()
	f, err := volume.ReadFile(mgmt, volume.HeartbeatFile, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	p, err := storageproxy.NewParser(storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	hb, err := p.ParseHeartbeat(f.Data)
	if err != nil || !hb.UpdatedAt.Equal(e.now) {
		t.Errorf("heartbeat = %v (%v), want %v", hb.UpdatedAt, err, e.now)
	}
}

func TestInitInterruptsWhatAKilledWorkerLeftRunning(t *testing.T) {
	e := newEnv(t)
	refresh := e.submit(e.key, storageproxy.Request{
		OperationID: "refresh_usage:" + volumeName + ":2027-01-15T08:00:00Z", Operation: storageproxy.OperationRefreshUsage, Attempt: 1,
	})
	create := e.submit(e.key, createReq(2, 1))
	// The state a worker leaves when it is killed during a run: claimed, with no result.
	for _, name := range []string{refresh, create} {
		fid, err := storageproxy.ParseFileName(name)
		if err != nil {
			t.Fatal(err)
		}
		signed, err := storageproxy.SignState(e.key, storageproxy.OperationState{
			OperationID: fid.OperationID, Attempt: fid.Attempt, StorageProxyID: id(1), Volume: volumeName, State: storageproxy.StateRunning,
		})
		if err != nil {
			t.Fatal(err)
		}
		data, err := signed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := volume.PublishExclusive(e.dir(volume.StateDir), name, data); err != nil {
			t.Fatal(err)
		}
	}
	release(t, e.exec)
	if err := e.exec.Init(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{refresh, create} {
		st := e.state(name)
		if st == nil || st.State != storageproxy.StateFailed || st.ErrorCode != storageproxy.CodeInterrupted {
			t.Errorf("state of %s = %+v, want failed, interrupted", name, st)
		}
	}
}

// release releases the lock of the volume, as the end of the worker process does.
func release(t *testing.T, x *executor.Executor) {
	t.Helper()
	defer func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	}()
}
