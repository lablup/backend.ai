package clientserver_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	user    = "user-1"
	lockEnv = "UPLOAD_TEST_LOCK"
)

// newUploadEnv is newEnv with the staging directory the worker makes and a token that uploads.
func newUploadEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	if err := os.Mkdir(e.staging(), 0o770); err != nil {
		t.Fatal(err)
	}
	e.claims.Sub = user
	e.claims.Operations = append(e.claims.Operations, vfolder.FileUpload)
	return e
}

func (e *env) staging() string { return filepath.Join(filepath.Dir(e.folder), volume.StagingDir) }

func metadata(path string, overwrite bool) string {
	m := "path " + base64.StdEncoding.EncodeToString([]byte(path))
	if overwrite {
		m += ",overwrite " + base64.StdEncoding.EncodeToString([]byte("true"))
	}
	return m
}

func (e *env) tus(extra map[string]string) http.Header {
	h := http.Header{"Authorization": {"Bearer " + e.token()}, "Tus-Resumable": {"1.0.0"}}
	for k, v := range extra {
		h.Set(k, v)
	}
	return h
}

func (e *env) create(path string, length int, overwrite bool) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(http.MethodPost, "/v1/uploads", e.tus(map[string]string{
		"Upload-Length": strconv.Itoa(length), "Upload-Metadata": metadata(path, overwrite),
	}), nil)
}

// start creates an upload and returns its URL.
func (e *env) start(path string, length int) string {
	e.t.Helper()
	w := e.create(path, length, false)
	expect(e.t, "create "+path+" "+w.Body.String(), w.Code, http.StatusCreated)
	return "/v1/" + w.Header().Get("Location")
}

func (e *env) appendHeader(offset int) http.Header {
	return e.tus(map[string]string{"Content-Type": "application/offset+octet-stream", "Upload-Offset": strconv.Itoa(offset)})
}

func (e *env) patch(url string, offset int, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(http.MethodPatch, url, e.appendHeader(offset), strings.NewReader(body))
}

func (e *env) head(url string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(http.MethodHead, url, e.tus(nil), nil)
}

func (e *env) offset(url string) string {
	e.t.Helper()
	w := e.head(url)
	expect(e.t, "head", w.Code, http.StatusOK)
	return w.Header().Get("Upload-Offset")
}

func (e *env) content(rel string) string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.folder, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func TestUploadInParts(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", len(digits))
	w := e.patch(url, 0, digits[:4])
	expect(t, "first part", w.Code, http.StatusNoContent)
	if w.Header().Get("Upload-Offset") != "4" || w.Header().Get("Tus-Resumable") != "1.0.0" || e.offset(url) != "4" {
		t.Errorf("after the first part: %v, head %s", w.Header(), e.offset(url))
	}
	if e.exists(filepath.Join(e.folder, "f")) {
		t.Fatal("the file is visible before its last byte")
	}
	if names := e.list(".", "").Body.String(); strings.Contains(names, volume.StagingDir) {
		t.Errorf("the listing has the staging directory: %s", names)
	}
	// A later token of the same user finishes it.
	e.claims.Exp++
	expect(t, "rest", e.patch(url, 4, digits[4:]).Code, http.StatusNoContent)
	info, err := os.Stat(filepath.Join(e.folder, "f"))
	if err != nil {
		t.Fatal(err)
	}
	if _, gid := volume.Owner(info); info.Mode() != 0o664 || int(gid) != os.Getgid() || e.content("f") != digits {
		t.Errorf("file %v gid %d content %q", info.Mode(), gid, e.content("f"))
	}
	// The last request again changes nothing.
	expect(t, "empty repeat", e.patch(url, len(digits), "").Code, http.StatusNoContent)
	expect(t, "stale repeat", e.patch(url, 4, digits[4:]).Code, http.StatusConflict)
	expect(t, "longer repeat", e.patch(url, len(digits), "x").Code, http.StatusRequestEntityTooLarge)
	if e.content("f") != digits || e.offset(url) != "10" {
		t.Errorf("after the repeats: %q, head %s", e.content("f"), e.offset(url))
	}
	// The zip of the whole vfolder has the uploaded file and nothing of the staging directory.
	archive := e.call(http.MethodGet, "/v1/archives?path=.", "")
	expect(t, "zip", archive.Code, http.StatusOK)
	z, err := zip.NewReader(bytes.NewReader(archive.Body.Bytes()), int64(archive.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 1 || z.File[0].Name != "f" {
		t.Errorf("zip entries = %v", z.File)
	}
	expect(t, "terminate", e.do(http.MethodDelete, url, e.tus(nil), nil).Code, http.StatusNoContent)
	expect(t, "head after the end", e.head(url).Code, http.StatusNotFound)
	if e.content("f") != digits {
		t.Error("the end of a complete upload removed its file")
	}
}

func TestUploadOfAnEmptyFileIsCompleteAtOnce(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("empty", 0)
	if e.content("empty") != "" || e.offset(url) != "0" {
		t.Errorf("content %q", e.content("empty"))
	}
}

func TestUploadRejectsBytes(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 4)
	expect(t, "first", e.patch(url, 0, "ab").Code, http.StatusNoContent)
	expect(t, "offset behind", e.patch(url, 0, "cd").Code, http.StatusConflict)
	expect(t, "offset ahead", e.patch(url, 3, "d").Code, http.StatusConflict)
	expect(t, "longer", e.patch(url, 2, "cde").Code, http.StatusRequestEntityTooLarge)
	// A body of unknown length is found too long while it is read.
	w := e.do(http.MethodPatch, url, e.appendHeader(2), io.MultiReader(strings.NewReader("cd"), strings.NewReader("e")))
	expect(t, "longer, chunked", w.Code, http.StatusRequestEntityTooLarge)
	if got := e.offset(url); got != "2" {
		t.Errorf("offset after the refused bytes = %s, want 2", got)
	}
	expect(t, "rest", e.patch(url, 2, "cd").Code, http.StatusNoContent)
	if e.content("f") != "abcd" {
		t.Errorf("content %q", e.content("f"))
	}
}

func TestUploadKeepsWhatArrivedBeforeAFailure(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 4)
	broken := io.MultiReader(strings.NewReader("ab"), failing{})
	w := e.do(http.MethodPatch, url, e.appendHeader(0), broken)
	expect(t, "cut", w.Code, http.StatusNoContent)
	if got := e.offset(url); got != "2" {
		t.Errorf("offset = %s, want 2", got)
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestUploadRefusals(t *testing.T) {
	e := newUploadEnv(t)
	e.put("taken", "old")
	e.mkdir("dir")
	url := e.start("f", 4)
	all := e.claims
	for name, c := range map[string]struct {
		got  *httptest.ResponseRecorder
		want int
	}{
		"exists":          {e.create("taken", 1, false), http.StatusConflict},
		"directory":       {e.create("dir", 1, true), http.StatusConflict},
		"no parent":       {e.create("none/f", 1, false), http.StatusNotFound},
		"file as parent":  {e.create("taken/f", 1, false), http.StatusBadRequest},
		"root":            {e.create(".", 1, false), http.StatusBadRequest},
		"not UTF-8":       {e.create("a\xff", 1, false), http.StatusBadRequest},
		"dot dot":         {e.create("../f", 1, false), http.StatusBadRequest},
		"negative length": {e.create("g", -1, false), http.StatusBadRequest},
		"deferred length": {e.do(http.MethodPost, "/v1/uploads", e.tus(map[string]string{"Upload-Defer-Length": "1", "Upload-Metadata": metadata("g", false)}), nil), http.StatusBadRequest},
		"no metadata":     {e.do(http.MethodPost, "/v1/uploads", e.tus(map[string]string{"Upload-Length": "1"}), nil), http.StatusBadRequest},
		"body":            {e.do(http.MethodPost, "/v1/uploads", e.tus(map[string]string{"Upload-Length": "1", "Upload-Metadata": metadata("g", false)}), strings.NewReader("x")), http.StatusBadRequest},
		"no version":      {e.do(http.MethodHead, url, http.Header{"Authorization": {"Bearer " + e.token()}}, nil), http.StatusPreconditionFailed},
		"content type":    {e.do(http.MethodPatch, url, e.tus(map[string]string{"Upload-Offset": "0"}), strings.NewReader("x")), http.StatusUnsupportedMediaType},
		"unknown id":      {e.head("/v1/uploads/" + strings.Repeat("0", 32)), http.StatusNotFound},
		"malformed id":    {e.head("/v1/uploads/x"), http.StatusNotFound},
	} {
		expect(t, name+" "+c.got.Body.String(), c.got.Code, c.want)
	}
	if e.content("taken") != "old" {
		t.Error("a refused upload changed a file")
	}
	for name, c := range map[string]struct {
		change func(*vfolder.FileTokenClaims)
		want   int
	}{
		"other user":    {func(c *vfolder.FileTokenClaims) { c.Sub = "user-2" }, http.StatusNotFound},
		"other vfolder": {func(c *vfolder.FileTokenClaims) { c.VFolderID = e.otherVFolder() }, http.StatusNotFound},
		"other prefix":  {func(c *vfolder.FileTokenClaims) { c.PathPrefix = "dir" }, http.StatusForbidden},
		"no upload":     {func(c *vfolder.FileTokenClaims) { c.Operations = c.Operations[:1] }, http.StatusForbidden},
		"read only":     {func(c *vfolder.FileTokenClaims) { c.ReadOnly = true }, http.StatusForbidden},
	} {
		e.claims = all
		c.change(&e.claims)
		expect(t, name+" head", e.head(url).Code, c.want)
		expect(t, name+" append", e.patch(url, 0, "x").Code, c.want)
		expect(t, name+" terminate", e.do(http.MethodDelete, url, e.tus(nil), nil).Code, c.want)
	}
	e.claims = all
	e.claims.PathPrefix = "dir"
	expect(t, "create outside the prefix", e.create("g", 1, false).Code, http.StatusForbidden)
	e.claims = all
	expect(t, "still there", e.head(url).Code, http.StatusOK)
}

// otherVFolder makes a second vfolder of the same quota scope.
func (e *env) otherVFolder() string {
	e.t.Helper()
	const id = "03000000-0000-0000-0000-000000000000"
	if err := os.MkdirAll(filepath.Join(filepath.Dir(e.folder), id), 0o775); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestUploadOverwriteAndTargetThatAppears(t *testing.T) {
	e := newUploadEnv(t)
	e.put("taken", "old")
	w := e.create("taken", 3, true)
	expect(t, "create with overwrite", w.Code, http.StatusCreated)
	expect(t, "overwrite", e.patch("/v1/"+w.Header().Get("Location"), 0, "new").Code, http.StatusNoContent)
	if e.content("taken") != "new" {
		t.Errorf("content %q", e.content("taken"))
	}

	url := e.start("late", 3)
	e.put("late", "old")
	expect(t, "a file that appeared", e.patch(url, 0, "new").Code, http.StatusConflict)
	// The bytes are all there and the file is not: not a success.
	w = e.head(url)
	if w.Code != http.StatusConflict || w.Header().Get("Upload-Offset") != "" || e.content("late") != "old" {
		t.Errorf("head of an unpublished upload: %d %v, content %q", w.Code, w.Header(), e.content("late"))
	}
	if err := os.Remove(filepath.Join(e.folder, "late")); err != nil {
		t.Fatal(err)
	}
	expect(t, "again", e.patch(url, 3, "").Code, http.StatusNoContent)
	if e.content("late") != "new" || e.offset(url) != "3" {
		t.Errorf("content %q", e.content("late"))
	}
}

// fill writes the bytes of an upload as a server that ended before the move leaves them.
func (e *env) fill(url, body string) string {
	e.t.Helper()
	name := filepath.Join(e.staging(), e.claims.VFolderID+"."+url[strings.LastIndex(url, "/")+1:]+".data")
	if err := os.WriteFile(name, []byte(body), 0o664); err != nil {
		e.t.Fatal(err)
	}
	return name
}

func TestHeadPublishesAnUploadThatWasNotMoved(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 3)
	data := e.fill(url, "abc")
	if got := e.offset(url); got != "3" || e.content("f") != "abc" || e.exists(data) {
		t.Errorf("offset %s", got)
	}

	url = e.start("late", 3)
	e.fill(url, "new")
	e.put("late", "old")
	expect(t, "head with the target taken", e.head(url).Code, http.StatusConflict)
	if e.content("late") != "old" {
		t.Errorf("content %q", e.content("late"))
	}
	if err := os.Remove(filepath.Join(e.folder, "late")); err != nil {
		t.Fatal(err)
	}
	if got := e.offset(url); got != "3" || e.content("late") != "new" {
		t.Errorf("offset %s after the target is free", got)
	}
}

func TestUploadInAFolderOfTheLayoutOfMain(t *testing.T) {
	e := newUploadEnv(t)
	scope := strings.ReplaceAll(strings.TrimPrefix(e.claims.QuotaScopeID, "user:"), "-", "")
	e.claims.RelativePath = scope + "/02/00/rest"
	e.folder = filepath.Join(e.root, e.claims.RelativePath)
	for _, d := range []string{e.folder, filepath.Join(e.root, scope, volume.StagingDir)} {
		if err := os.MkdirAll(d, 0o775); err != nil {
			t.Fatal(err)
		}
	}
	url := e.start("f", 3)
	expect(t, "append", e.patch(url, 0, "abc").Code, http.StatusNoContent)
	if e.content("f") != "abc" || e.offset(url) != "3" {
		t.Errorf("content %q", e.content("f"))
	}
	infos, err := os.ReadDir(filepath.Join(e.root, scope, volume.StagingDir))
	if err != nil || len(infos) != 1 {
		t.Errorf("staging of the scope of main = %v (%v), want the info file", infos, err)
	}
}

func TestUploadSizeLimitAndStaging(t *testing.T) {
	e := newUploadEnv(t)
	if err := os.Remove(e.staging()); err != nil {
		t.Fatal(err)
	}
	w := e.create("f", 1, false)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "upload_staging_unavailable") {
		t.Errorf("without staging: %d %s", w.Code, w.Body)
	}
	h, err := clientserver.New(clientserver.Options{
		Volumes: []volume.Location{{Name: volumeName, Root: e.root}},
		Keys:    vfolder.FileTokenKeys{Name: proxyName, Keys: map[string][]byte{"v1": e.key}}, MaxUploadSize: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h.Routes()
	expect(t, "too large", e.create("f", 5, false).Code, http.StatusRequestEntityTooLarge)
	o := e.do(http.MethodOptions, "/v1/uploads", http.Header{}, nil)
	got := o.Header()
	if o.Code != http.StatusNoContent || got.Get("Tus-Max-Size") != "4" || got.Get("Tus-Version") != "1.0.0" || got.Get("Tus-Extension") != "creation,termination" {
		t.Errorf("options: %d %v", o.Code, got)
	}
}

func TestUploadCORSAndMethodOverride(t *testing.T) {
	e := newUploadEnv(t)
	w := e.do(http.MethodOptions, "/v1/uploads/x", http.Header{"Origin": {origin}, "Access-Control-Request-Method": {"PATCH"}}, nil)
	h := w.Header()
	if !strings.Contains(h.Get("Access-Control-Allow-Methods"), "PATCH") || !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Upload-Offset") ||
		!strings.Contains(h.Get("Access-Control-Expose-Headers"), "Location") {
		t.Errorf("preflight: %v", h)
	}
	url := e.start("f", 1)
	header := e.appendHeader(0)
	header.Set("X-HTTP-Method-Override", "PATCH")
	expect(t, "override", e.do(http.MethodPost, url, header, strings.NewReader("x")).Code, http.StatusNoContent)
	if e.content("f") != "x" {
		t.Errorf("content %q", e.content("f"))
	}
}

// send starts an append whose body the test writes, and returns after the server has read a byte.
func (e *env) send(url string) (body *io.PipeWriter, done chan int) {
	e.t.Helper()
	r, w := io.Pipe()
	header := e.appendHeader(0)
	done = make(chan int, 1)
	go func() {
		done <- e.do(http.MethodPatch, url, header, r).Code
	}()
	if _, err := w.Write([]byte("a")); err != nil {
		e.t.Fatal(err)
	}
	return w, done
}

func TestOneAppendAtATimeInAProcess(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 3)
	body, done := e.send(url)
	w := e.patch(url, 0, "zzz")
	if w.Code != http.StatusLocked || !strings.Contains(w.Body.String(), "upload_locked") {
		t.Errorf("second append: %d %s", w.Code, w.Body)
	}
	expect(t, "terminate while appending", e.do(http.MethodDelete, url, e.tus(nil), nil).Code, http.StatusLocked)
	expect(t, "head while appending", e.head(url).Code, http.StatusOK)
	if _, err := body.Write([]byte("bc")); err != nil {
		t.Fatal(err)
	}
	if err := body.CloseWithError(nil); err != nil {
		t.Fatal(err)
	}
	expect(t, "first append", <-done, http.StatusNoContent)
	if e.content("f") != "abc" {
		t.Errorf("content %q", e.content("f"))
	}
}

// TestHoldUploadLock is the other server of TestOneAppendAtATimeAcrossProcesses: it holds the
// fcntl lock of the file of the environment until its input ends.
func TestHoldUploadLock(t *testing.T) {
	name := os.Getenv(lockEnv)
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

func TestOneAppendAtATimeAcrossProcesses(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 3)
	id := url[strings.LastIndex(url, "/")+1:]
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestHoldUploadLock$")
	cmd.Env = append(os.Environ(), lockEnv+"="+filepath.Join(e.staging(), e.claims.VFolderID+"."+id+".data"))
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
	defer func() { _ = cmd.Wait() }()
	defer func() { _ = stdin.Close() }()
	if _, err := io.ReadFull(stdout, make([]byte, len("locked\n"))); err != nil {
		t.Fatal(err)
	}
	w := e.patch(url, 0, "abc")
	if w.Code != http.StatusLocked || !strings.Contains(w.Body.String(), "upload_locked") {
		t.Errorf("append while another process holds it: %d %s", w.Code, w.Body)
	}
	// All the bytes and not moved yet: a held upload is not reported as complete.
	e.fill(url, "abc")
	expect(t, "head of a full upload another process holds", e.head(url).Code, http.StatusLocked)
}

func TestASweptOrPurgedUploadIsNotFound(t *testing.T) {
	e := newUploadEnv(t)
	url := e.start("f", 3)
	expect(t, "first", e.patch(url, 0, "a").Code, http.StatusNoContent)
	v, err := volume.NewVFS(volume.VFSOptions{Name: volumeName, Root: e.root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = v.Close() }()
	// A clock ahead of the retention period.
	r, err := v.SweepUploads(context.Background(), volume.UploadSweep{Retention: -time.Hour, Limit: 10})
	if err != nil || r.Removed != 1 {
		t.Fatalf("sweep = %+v, %v", r, err)
	}
	expect(t, "head", e.head(url).Code, http.StatusNotFound)
	expect(t, "patch", e.patch(url, 1, "bc").Code, http.StatusNotFound)
	expect(t, "delete", e.do(http.MethodDelete, url, e.tus(nil), nil).Code, http.StatusNotFound)
	// What the purge of the vfolder leaves: no folder and no file of the upload.
	url = e.start("g", 3)
	if err := os.RemoveAll(e.folder); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(e.staging()); err != nil {
		t.Fatal(err)
	}
	expect(t, "head of a purged vfolder", e.head(url).Code, http.StatusNotFound)
	expect(t, "patch of a purged vfolder", e.patch(url, 0, "abc").Code, http.StatusNotFound)
	expect(t, "delete of a purged vfolder", e.do(http.MethodDelete, url, e.tus(nil), nil).Code, http.StatusNotFound)
}

// serveUploads serves an environment on a real connection with short deadlines. stop ends the
// context of the requests, as the stop of the server does.
func serveUploads(t *testing.T, e *env, idle time.Duration) (base string, stop context.CancelFunc) {
	t.Helper()
	h, err := clientserver.New(clientserver.Options{
		Volumes: []volume.Location{{Name: volumeName, Root: e.root}},
		Keys:    vfolder.FileTokenKeys{Name: proxyName, Keys: map[string][]byte{"v1": e.key}},
		// Shorter than the transfers, so a deadline of the whole request would cut them.
		BodyReadTimeout: idle / 2, TransferIdleTimeout: idle,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	srv := httptest.NewUnstartedServer(h.Routes())
	srv.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, cancel
}

// stream sends an append of length bytes over the connection and returns the writer of its body.
func (e *env) stream(url string, length int) (*io.PipeWriter, chan int) {
	e.t.Helper()
	r, w := io.Pipe()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPatch, url, r)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header, req.ContentLength = e.appendHeader(0), int64(length)
	done := make(chan int, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		defer func() { _ = res.Body.Close() }()
		done <- res.StatusCode
	}()
	return w, done
}

// waitOffset waits until the server has the bytes and takes the next request.
func (e *env) waitOffset(url, want string) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for e.offset(url) != want {
		if time.Now().After(deadline) {
			e.t.Fatalf("offset = %s, want %s", e.offset(url), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSlowAppendIsNotCutAndASilentOneIs(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a deadline")
	}
	e := newUploadEnv(t)
	slow := e.start("slow", 8)
	silent := e.start("silent", 8)
	base, _ := serveUploads(t, e, 400*time.Millisecond)
	body, done := e.stream(base+slow, 8)
	for range 8 {
		time.Sleep(100 * time.Millisecond)
		if _, err := body.Write([]byte("a")); err != nil {
			t.Fatal(err)
		}
	}
	_ = body.CloseWithError(nil)
	expect(t, "slow append", <-done, http.StatusNoContent)

	body, done = e.stream(base+silent, 8)
	defer func() { _ = body.Close() }()
	if _, err := body.Write([]byte("ab")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a silent client is not cut")
	}
	e.waitOffset(silent, "2")
}

func TestAppendKeepsItsBytesWhenTheServerStops(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a deadline")
	}
	e := newUploadEnv(t)
	url := e.start("f", 8)
	base, stop := serveUploads(t, e, time.Minute)
	body, done := e.stream(base+url, 8)
	defer func() { _ = body.Close() }()
	if _, err := body.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	e.waitOffset(url, "3")
	stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stop waits for a silent client")
	}
	e.waitOffset(url, "3")
}
