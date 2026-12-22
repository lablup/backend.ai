package clientserver_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/storageproxy/clientfiles/gen"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	volumeName = "vol1"
	proxyName  = "proxy-a"
	origin     = "https://webui.example.com"
)

type env struct {
	t    *testing.T
	h    http.Handler
	root string
	// folder is the vfolder root and outside a directory of the volume that no token reaches.
	folder  string
	outside string
	claims  vfolder.FileTokenClaims
	key     []byte
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	scope, vf := uuid.UUID{1}.String(), uuid.UUID{2}.String()
	folder := filepath.Join(root, "user", scope, vf)
	outside := filepath.Join(root, "outside")
	for _, d := range []string{folder, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	key := bytes.Repeat([]byte{'k'}, vfolder.MinFileTokenKeyBytes)
	gid := os.Getgid()
	h, err := clientserver.New(clientserver.Options{
		Volumes:        []volume.Location{{Name: volumeName, Root: root}},
		Keys:           vfolder.FileTokenKeys{Name: proxyName, Keys: map[string][]byte{"v1": key}},
		DataGID:        &gid,
		AllowedOrigins: []string{origin},
		MaxListEntries: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, h: h.Routes(), root: root, folder: folder, outside: outside, key: key, claims: vfolder.FileTokenClaims{
		Aud: proxyName, Exp: time.Now().Add(time.Hour).Unix(), Volume: volumeName, QuotaScopeID: "user:" + scope,
		VFolderID: vf, PathPrefix: vfolder.RootPath,
		Operations: []vfolder.FileOperation{vfolder.FileList, vfolder.FileMkdir, vfolder.FileRename, vfolder.FileDelete, vfolder.FileDownload},
	}}
	e.write(filepath.Join(outside, "secret"))
	return e
}

func (e *env) write(p string) {
	e.t.Helper()
	if err := os.WriteFile(p, []byte("x"), 0o664); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) mkdir(rel string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Join(e.folder, rel), 0o775); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) link(target, rel string) {
	e.t.Helper()
	if err := os.Symlink(target, filepath.Join(e.folder, rel)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func (e *env) do(method, target string, header http.Header, body io.Reader) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(method, target, body)
	r.Header = header
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *env) token() string {
	e.t.Helper()
	s, err := vfolder.SignFileToken("v1", e.key, e.claims)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *env) call(method, target, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	h := http.Header{"Authorization": {"Bearer " + e.token()}, "Content-Type": {"application/json"}}
	return e.do(method, target, h, strings.NewReader(body))
}

func (e *env) list(p, cursor string) *httptest.ResponseRecorder {
	e.t.Helper()
	q := url.Values{"path": {p}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	return e.call(http.MethodGet, "/v1/files?"+q.Encode(), "")
}

func (e *env) mk(p string) int {
	return e.call(http.MethodPost, "/v1/files/mkdir", `{"path":"`+p+`"}`).Code
}

func (e *env) rename(from, to string) int {
	return e.call(http.MethodPost, "/v1/files/rename", `{"path":"`+from+`","new_path":"`+to+`"}`).Code
}

func (e *env) delete(p string, recursive bool) int {
	q := url.Values{"path": {p}}
	if recursive {
		q.Set("recursive", "true")
	}
	return e.call(http.MethodDelete, "/v1/files?"+q.Encode(), "").Code
}

func expect(t *testing.T, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s: status %d, want %d", what, got, want)
	}
}

func TestFileOperations(t *testing.T) {
	e := newEnv(t)
	expect(t, "mkdir", e.mk("d"), http.StatusNoContent)
	info, err := os.Stat(filepath.Join(e.folder, "d"))
	if err != nil || info.Mode().Perm() != 0o775 || info.Mode()&os.ModeSetgid == 0 {
		t.Fatalf("the made directory: %v %v", info, err)
	}
	expect(t, "mkdir of an existing path", e.mk("d"), http.StatusConflict)
	expect(t, "mkdir without a parent", e.mk("no/d"), http.StatusNotFound)

	e.write(filepath.Join(e.folder, "a"))
	e.write(filepath.Join(e.folder, "b"))
	expect(t, "rename onto a file", e.rename("a", "b"), http.StatusConflict)
	e.mkdir("empty")
	expect(t, "rename onto an empty directory", e.rename("d", "empty"), http.StatusConflict)
	expect(t, "rename into itself", e.rename("d", "d/sub"), http.StatusBadRequest)
	expect(t, "rename", e.rename("a", "d/a"), http.StatusNoContent)
	if e.exists(filepath.Join(e.folder, "a")) || !e.exists(filepath.Join(e.folder, "d", "a")) {
		t.Error("the file did not move")
	}

	var names []string
	cursor := ""
	for range 5 {
		w := e.list(".", cursor)
		var page gen.FileList
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		for _, f := range page.Entries {
			names = append(names, f.Name+":"+string(f.Type))
			if f.Name == "b" && (f.Size != 1 || f.Mode == "" || f.ModifiedAt.IsZero()) {
				t.Errorf("entry of b: %+v", f)
			}
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if want := []string{"b:file", "d:directory", "empty:directory"}; !slices.Equal(names, want) {
		t.Errorf("list = %v, want %v", names, want)
	}

	expect(t, "delete a directory that is not empty", e.delete("d", false), http.StatusConflict)
	expect(t, "delete recursive", e.delete("d", true), http.StatusNoContent)
	expect(t, "delete a file", e.delete("b", false), http.StatusNoContent)
	expect(t, "delete a missing path", e.delete("b", false), http.StatusNotFound)
	expect(t, "delete the root", e.delete(".", true), http.StatusBadRequest)
	expect(t, "rename the root", e.rename(".", "x"), http.StatusBadRequest)
	expect(t, "rename onto the root", e.rename("empty", "."), http.StatusBadRequest)
	if e.exists(filepath.Join(e.folder, "d")) || e.exists(filepath.Join(e.folder, "b")) || !e.exists(e.folder) {
		t.Error("the deletion is not on the disk")
	}
}

func TestPathsOutsideTheVFolder(t *testing.T) {
	e := newEnv(t)
	e.link(e.outside, "out")
	e.mkdir("in")
	e.write(filepath.Join(e.folder, "f"))
	for _, p := range []string{"..", "../outside", "/etc", "in/../../x", "out", "out/x"} {
		if p != "out" {
			expect(t, "mkdir "+p, e.mk(p), http.StatusBadRequest)
			expect(t, "delete "+p, e.delete(p, true), http.StatusBadRequest)
			expect(t, "rename from "+p, e.rename(p, "g"), http.StatusBadRequest)
			expect(t, "rename to "+p, e.rename("f", p), http.StatusBadRequest)
		}
		expect(t, "list "+p, e.list(p, "").Code, http.StatusBadRequest)
	}
	// A link itself is listed and deleted; its target stays.
	first := e.list(".", "")
	var page gen.FileList
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || page.NextCursor == nil {
		t.Fatalf("list: %d %s", first.Code, first.Body)
	}
	if w := e.list(".", *page.NextCursor); !strings.Contains(w.Body.String(), `"type":"symlink"`) {
		t.Errorf("list = %s", w.Body)
	}
	expect(t, "delete the link", e.delete("out", true), http.StatusNoContent)
	if !e.exists(filepath.Join(e.outside, "secret")) || e.exists(filepath.Join(e.folder, "out")) {
		t.Error("the link was followed")
	}
	// A link inside the vfolder is not followed either: it would leave the path prefix.
	e.link("..", "in/up")
	expect(t, "list through an inner link", e.list("in/up", "").Code, http.StatusBadRequest)
}

func TestToken(t *testing.T) {
	e := newEnv(t)
	e.mkdir("p/q")
	e.write(filepath.Join(e.folder, "other"))
	valid := e.claims

	e.claims.PathPrefix = "p"
	expect(t, "inside the prefix", e.list("p/q", "").Code, http.StatusOK)
	expect(t, "outside the prefix", e.list(".", "").Code, http.StatusForbidden)
	expect(t, "rename out of the prefix", e.rename("p/q", "q"), http.StatusForbidden)
	expect(t, "rename into the prefix", e.rename("other", "p/other"), http.StatusForbidden)

	e.claims = valid
	e.claims.Operations = []vfolder.FileOperation{vfolder.FileList}
	expect(t, "mkdir not allowed", e.mk("x"), http.StatusForbidden)
	expect(t, "delete not allowed", e.delete("other", false), http.StatusForbidden)
	expect(t, "rename not allowed", e.rename("other", "x"), http.StatusForbidden)

	e.claims = valid
	e.claims.ReadOnly = true
	expect(t, "delete with a read-only token", e.delete("other", false), http.StatusForbidden)

	e.claims = valid
	e.claims.Exp = time.Now().Unix() - 1
	expect(t, "expired", e.list(".", "").Code, http.StatusUnauthorized)

	e.claims = valid
	e.claims.Aud = "proxy-b"
	expect(t, "another proxy", e.list(".", "").Code, http.StatusUnauthorized)

	expect(t, "no token", e.do(http.MethodGet, "/v1/files", http.Header{}, nil).Code, http.StatusUnauthorized)
	expect(t, "a path of the Manager worker", e.do(http.MethodGet, "/v1/heartbeat", http.Header{}, nil).Code, http.StatusNotFound)
	if !e.exists(filepath.Join(e.folder, "other")) || !e.exists(filepath.Join(e.folder, "p", "q")) {
		t.Error("a refused request changed the files")
	}
}

func TestPermissionDenied(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root is not refused by a file mode")
	}
	e := newEnv(t)
	e.mkdir("ro")
	dir := filepath.Join(e.folder, "ro")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	w := e.call(http.MethodPost, "/v1/files/mkdir", `{"path":"ro/x"}`)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "permission_denied") {
		t.Errorf("mkdir in a read-only directory: %d %s", w.Code, w.Body)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("the mode changed: %v %v", info, err)
	}
}

func TestHeadersAndCORS(t *testing.T) {
	e := newEnv(t)
	w := e.do(http.MethodOptions, "/v1/files", http.Header{"Origin": {origin}, "Access-Control-Request-Method": {"DELETE"}}, nil)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != origin || w.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Errorf("preflight: %d %v", w.Code, w.Header())
	}
	w = e.do(http.MethodOptions, "/v1/files", http.Header{"Origin": {"https://other.example.com"}, "Access-Control-Request-Method": {"DELETE"}}, nil)
	for name := range w.Header() {
		if strings.HasPrefix(name, "Access-Control-") {
			t.Errorf("preflight of an origin not in the list has %s", name)
		}
	}
	w = e.do(http.MethodGet, "/v1/files", http.Header{"Origin": {origin}, "Authorization": {"Bearer " + e.token()}}, nil)
	if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != origin || w.Header().Get("Content-Disposition") != "attachment" {
		t.Errorf("response to an allowed origin: %d %v", w.Code, w.Header())
	}
	w = e.do(http.MethodGet, "/v1/files", http.Header{"Origin": {"https://other.example.com"}}, nil)
	h := w.Header()
	if h.Get("Access-Control-Allow-Origin") != "" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Disposition") != "attachment" || h.Get("Content-Security-Policy") != "sandbox" || h.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("headers: %v", h)
	}
}

func TestNoKeyRefusesEveryToken(t *testing.T) {
	e := newEnv(t)
	h, err := clientserver.New(clientserver.Options{Volumes: []volume.Location{{Name: volumeName, Root: e.root}}})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h.Routes()
	expect(t, "list with no key", e.list(".", "").Code, http.StatusUnauthorized)
}

func TestVolumeNotServed(t *testing.T) {
	e := newEnv(t)
	e.claims.Volume = "vol2"
	expect(t, "list", e.list(".", "").Code, http.StatusNotFound)
}

// The file systems of macOS refuse a name that is not UTF-8.
func TestNameThatIsNotUTF8(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(filepath.Join(e.folder, "a\xff"), nil, 0o664); err != nil {
		t.Skipf("the file system refuses the name: %v", err)
	}
	if w := e.list(".", ""); !strings.Contains(w.Body.String(), `"invalid_name":true`) {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
}

// A body that does not arrive ends at the read timeout, whatever answers the request.
func TestSlowBody(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a deadline")
	}
	h, err := clientserver.New(clientserver.Options{BodyReadTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/v1/files/mkdir", http.StatusBadRequest},
		{http.MethodPost, "/nope", http.StatusBadRequest},
		{http.MethodOptions, "/v1/files", http.StatusNoContent},
	} {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			body, send := io.Pipe()
			t.Cleanup(func() { _ = send.Close() })
			req, err := http.NewRequestWithContext(t.Context(), c.method, srv.URL+c.path, body)
			if err != nil {
				t.Fatal(err)
			}
			req.ContentLength = 100
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			expect(t, "a body that does not arrive", resp.StatusCode, c.want)
		})
	}
}
