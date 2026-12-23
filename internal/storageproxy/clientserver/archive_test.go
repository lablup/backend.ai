package clientserver_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func archiveURL(paths ...string) string {
	return "/v1/archives?" + url.Values{"path": paths}.Encode()
}

func (e *env) archive(paths ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(http.MethodGet, archiveURL(paths...), http.Header{"Authorization": {"Bearer " + e.token()}}, nil)
}

func readEntry(t *testing.T, f *zip.File) []byte {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("%s: %v", f.Name, err)
	}
	return b
}

// unzip returns the content of the entries of a complete zip by their names. Reading checks the
// CRC and the size of each.
func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range r.File {
		b := readEntry(t, f)
		// Made on Unix, so an unzip keeps the UTF-8 names.
		if f.CreatorVersion>>8 != 3 {
			t.Errorf("%s: made by %d", f.Name, f.CreatorVersion>>8)
		}
		if f.Method != zip.Store {
			t.Errorf("%s: method %d", f.Name, f.Method)
		}
		out[f.Name] = string(b)
	}
	return out
}

func equalEntries(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: entries %q, want %q", what, got, want)
		return
	}
	for name, body := range want {
		if g, ok := got[name]; !ok || g != body {
			t.Errorf("%s: %s = %q (%v), want %q", what, name, g, ok, body)
		}
	}
}

func TestArchive(t *testing.T) {
	e := newEnv(t)
	e.mkdir("d/sub/빈 폴더")
	e.mkdir("other")
	e.put("d/a.txt", "a")
	e.put("d/sub/한글 파일.txt", "한글")
	e.put("f1", "one")
	e.put("other/f2", "two")
	e.link(filepath.Join(e.outside, "secret"), "d/out")
	e.link("a.txt", "d/in")
	if err := unix.Mkfifo(filepath.Join(e.folder, "d", "fifo"), 0o664); err != nil {
		t.Fatal(err)
	}
	modified := time.Date(2025, 3, 4, 5, 6, 8, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(e.folder, "f1"), modified, modified); err != nil {
		t.Fatal(err)
	}
	dir := map[string]string{"d/": "", "d/a.txt": "a", "d/sub/": "", "d/sub/한글 파일.txt": "한글", "d/sub/빈 폴더/": ""}
	mixed := map[string]string{"d/": "", "d/a.txt": "a", "d/sub/": "", "d/sub/한글 파일.txt": "한글", "d/sub/빈 폴더/": "", "f1": "one", "f2": "two"}
	for _, c := range []struct {
		what  string
		paths []string
		name  string
		want  map[string]string
	}{
		{"a directory", []string{"d"}, "d.zip", dir},
		{"a file", []string{"other/f2"}, "f2.zip", map[string]string{"f2": "two"}},
		{"files", []string{"f1", "other/f2"}, "archive.zip", map[string]string{"f1": "one", "f2": "two"}},
		{"mixed", []string{"d", "f1", "other/f2"}, "archive.zip", mixed},
		{"a nested directory", []string{"d/sub"}, "sub.zip", map[string]string{"sub/": "", "sub/한글 파일.txt": "한글", "sub/빈 폴더/": ""}},
		{"the root", []string{"."}, "archive.zip", map[string]string{"d/": "", "d/a.txt": "a", "d/sub/": "", "d/sub/한글 파일.txt": "한글", "d/sub/빈 폴더/": "", "f1": "one", "other/": "", "other/f2": "two"}},
	} {
		w := e.archive(c.paths...)
		h := w.Header()
		_, params, err := mime.ParseMediaType(h.Get("Content-Disposition"))
		if w.Code != http.StatusOK || err != nil || params["filename"] != c.name {
			t.Fatalf("%s: %d %q %v", c.what, w.Code, h.Get("Content-Disposition"), err)
		}
		if h.Get("Content-Type") != "application/zip" || h.Get("Accept-Ranges") != "none" || h.Get("Cache-Control") != "no-store" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "sandbox" || h.Get("Content-Length") != "" {
			t.Errorf("%s: headers %v", c.what, h)
		}
		equalEntries(t, c.what, unzip(t, w.Body.Bytes()), c.want)
	}
	auth := http.Header{"Authorization": {"Bearer " + e.token()}, "Range": {"bytes=0-1"}}
	ranged := e.do(http.MethodGet, archiveURL("f1"), auth, nil)
	expect(t, "range", ranged.Code, http.StatusOK)
	equalEntries(t, "range", unzip(t, ranged.Body.Bytes()), map[string]string{"f1": "one"})
	r, err := zip.NewReader(bytes.NewReader(ranged.Body.Bytes()), int64(ranged.Body.Len()))
	if err != nil || !r.File[0].Modified.Equal(modified) {
		t.Errorf("modified %v %v, want %v", r.File[0].Modified, err, modified)
	}
	query := e.do(http.MethodGet, archiveURL("f1", "other/f2")+"&token="+e.token(), http.Header{}, nil)
	expect(t, "query token", query.Code, http.StatusOK)
	equalEntries(t, "query token", unzip(t, query.Body.Bytes()), map[string]string{"f1": "one", "f2": "two"})
	head := e.do(http.MethodHead, archiveURL("d"), auth, nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("head: %d %d bytes", head.Code, head.Body.Len())
	}
}

func TestArchiveRefused(t *testing.T) {
	e := newEnv(t)
	e.mkdir("p/d")
	e.mkdir("q")
	e.put("p/f", "x")
	e.put("q/f", "x")
	e.put("other", "x")
	e.link("f", "p/link")
	if err := unix.Mkfifo(filepath.Join(e.folder, "p", "fifo"), 0o664); err != nil {
		t.Fatal(err)
	}
	valid := e.claims
	for what, c := range map[string]struct {
		paths []string
		want  int
	}{
		"no path":            {nil, http.StatusBadRequest},
		"too many":           {slices.Repeat([]string{"other"}, 1001), http.StatusBadRequest},
		"invalid":            {[]string{"other", "../x"}, http.StatusBadRequest},
		"missing":            {[]string{"other", "none"}, http.StatusNotFound},
		"a link":             {[]string{"other", "p/link"}, http.StatusBadRequest},
		"a fifo":             {[]string{"p/fifo"}, http.StatusBadRequest},
		"one name":           {[]string{"p/f", "q/f"}, http.StatusBadRequest},
		"the same twice":     {[]string{"other", "other"}, http.StatusBadRequest},
		"a path inside":      {[]string{"p", "p/d"}, http.StatusBadRequest},
		"a path inside, far": {[]string{"p/d", "other", "p"}, http.StatusBadRequest},
		"the root and more":  {[]string{".", "other"}, http.StatusBadRequest},
	} {
		w := e.archive(c.paths...)
		expect(t, what, w.Code, c.want)
		if w.Header().Get("Content-Type") == "application/zip" {
			t.Errorf("%s: a zip", what)
		}
	}
	e.claims.PathPrefix = "p"
	expect(t, "inside the prefix", e.archive("p/f", "p/d").Code, http.StatusOK)
	expect(t, "one outside the prefix", e.archive("p/f", "other").Code, http.StatusForbidden)
	expect(t, "the root above the prefix", e.archive(".").Code, http.StatusForbidden)
	e.claims = valid
	e.claims.Operations = []vfolder.FileOperation{vfolder.FileList}
	expect(t, "download not allowed", e.archive("other").Code, http.StatusForbidden)
}

func TestArchiveOfAnUnreadablePath(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root is not refused by a file mode")
	}
	e := newEnv(t)
	e.put("ok", "x")
	e.put("secret", "x")
	if err := os.Chmod(filepath.Join(e.folder, "secret"), 0); err != nil {
		t.Fatal(err)
	}
	w := e.archive("ok", "secret")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "permission_denied") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// server serves the archive with the options of o added, and ends the requests with ctx. done
// receives once for each request that ended.
type server struct {
	url  string
	done chan struct{}
}

func (e *env) serve(ctx context.Context, o clientserver.Options) server {
	e.t.Helper()
	o.Volumes = []volume.Location{{Name: volumeName, Root: e.root}}
	o.Keys = vfolder.FileTokenKeys{Name: proxyName, Keys: map[string][]byte{"v1": e.key}}
	h, err := clientserver.New(o)
	if err != nil {
		e.t.Fatal(err)
	}
	done := make(chan struct{}, 1)
	routes := h.Routes()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { done <- struct{}{} }()
		routes.ServeHTTP(w, r)
	}))
	srv.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	srv.Start()
	e.t.Cleanup(srv.Close)
	return server{url: srv.URL, done: done}
}

func (e *env) request(s server, target string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodGet, s.url+target, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.token())
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

// nest makes a chain of depth directories below dir, each from its parent, since the whole path is
// longer than the system takes.
func nest(t *testing.T, dir, name string, depth int) {
	t.Helper()
	fd, err := unix.Open(dir, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for range depth {
		fd = child(t, fd, name)
	}
	defer func() { _ = unix.Close(fd) }()
}

// child makes the directory name in fd, opens it and closes fd.
func child(t *testing.T, fd int, name string) int {
	t.Helper()
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Mkdirat(fd, name, 0o775); err != nil {
		t.Fatal(err)
	}
	next, err := unix.Openat(fd, name, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// A `\` in a name is stored escaped, so no unzip takes it for a separator. An entry that is left out
// counts as an entry.
func TestArchiveNames(t *testing.T) {
	e := newEnv(t)
	e.mkdir("d")
	e.put(`d/..\..\evil.bat`, "x")
	e.put(`d/a\b`, "y")
	w := e.archive("d")
	expect(t, "backslashes", w.Code, http.StatusOK)
	equalEntries(t, "backslashes", unzip(t, w.Body.Bytes()), map[string]string{"d/": "", "d/..%5C..%5Cevil.bat": "x", "d/a%5Cb": "y"})
	e.mkdir("links")
	for _, name := range []string{"1", "2", "3"} {
		e.link("x", "links/"+name)
	}
	s := e.serve(t.Context(), clientserver.Options{MaxArchiveEntries: 3})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+archiveURL("links"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.token())
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		defer func() { _ = resp.Body.Close() }()
		_, err = io.ReadAll(resp.Body)
	}
	if err == nil {
		t.Errorf("links over the limit: the response ended")
	}
}

// A failure after the response started cuts the response, so the client sees an error, and the log
// names the path.
func TestArchiveCut(t *testing.T) {
	e := newEnv(t)
	log := captureLog(t)
	e.mkdir("d")
	// More than the buffers of the server hold, so the response has started at the failure.
	e.put("d/a", strings.Repeat("a", 1<<20))
	e.put("d/b", "x")
	cut := func(what string, s server, path string) {
		t.Helper()
		log.Reset()
		resp := e.request(s, archiveURL("d"))
		defer func() { _ = resp.Body.Close() }()
		expect(t, what, resp.StatusCode, http.StatusOK)
		body, err := io.ReadAll(resp.Body)
		<-s.done
		if err == nil {
			t.Errorf("%s: the response ended", what)
		}
		if _, err := zip.NewReader(bytes.NewReader(body), int64(len(body))); err == nil {
			t.Errorf("%s: a complete zip", what)
		}
		if !strings.Contains(log.String(), "archive cut") || !strings.Contains(log.String(), path) {
			t.Errorf("%s: log %s", what, log)
		}
	}
	// The path, d/a, d/b and d/z are within the limit, and the name below d/z is over it.
	e.mkdir("d/z")
	e.put("d/z/y", "x")
	cut("too many entries", e.serve(t.Context(), clientserver.Options{MaxArchiveEntries: 4}), "more than 4 entries")
	// d/ and d/a are within 600 bytes, and d/b is over them.
	cut("a central directory too large", e.serve(t.Context(), clientserver.Options{MaxArchiveIndexBytes: 600}), "d/b")
	long := strings.Repeat("n", 250)
	nest(t, filepath.Join(e.folder, "d", "z"), long, vfolder.MaxPathPrefixBytes/len(long)+1)
	cut("a name too long", e.serve(t.Context(), clientserver.Options{}), "longer than 4096 bytes")
	if os.Getuid() == 0 {
		return
	}
	if err := os.Chmod(filepath.Join(e.folder, "d", "b"), 0); err != nil {
		t.Fatal(err)
	}
	cut("an unreadable file", e.serve(t.Context(), clientserver.Options{}), "d/b")
}

// big makes a file of zeros larger than the buffers of a connection, so the server waits for the
// client while it writes it.
const bigBytes = 64 << 20

func (e *env) big(rel string) {
	e.t.Helper()
	e.put(rel, "")
	if err := os.Truncate(filepath.Join(e.folder, rel), bigBytes); err != nil {
		e.t.Fatal(err)
	}
}

func TestArchiveOfFilesThatChange(t *testing.T) {
	for _, change := range []struct {
		what string
		size int64
		want func(n int) bool
	}{
		{"shrunk", 1 << 20, func(n int) bool { return n >= 1<<20 && n < bigBytes }},
		{"grown", bigBytes + 1<<20, func(n int) bool { return n == bigBytes }},
	} {
		e := newEnv(t)
		e.mkdir("d")
		e.big("d/a")
		e.put("d/b", "gone")
		e.put("d/c", "kept")
		s := e.serve(t.Context(), clientserver.Options{})
		resp := e.request(s, archiveURL("d"))
		defer func() { _ = resp.Body.Close() }()
		head := make([]byte, 1024)
		if _, err := io.ReadFull(resp.Body, head); err != nil {
			t.Fatal(err)
		}
		// d/b first: the server finishes d/a and opens d/b as soon as d/a shrinks.
		if err := os.Remove(filepath.Join(e.folder, "d", "b")); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(filepath.Join(e.folder, "d", "a"), change.size); err != nil {
			t.Fatal(err)
		}
		rest, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		got := unzip(t, append(head, rest...))
		if _, gone := got["d/b"]; gone || got["d/c"] != "kept" || !change.want(len(got["d/a"])) {
			t.Errorf("%s: %d entries, d/a of %d bytes, d/b %v", change.what, len(got), len(got["d/a"]), gone)
		}
	}
}

// The request ends, and the walk with it, when the client leaves and when the server stops, also
// while the client reads nothing.
func TestArchiveStops(t *testing.T) {
	e := newEnv(t)
	e.mkdir("d")
	e.big("d/a")
	for _, leave := range []bool{true, false} {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		s := e.serve(ctx, clientserver.Options{})
		resp := e.request(s, archiveURL("d"))
		defer func() { _ = resp.Body.Close() }()
		if _, err := io.ReadFull(resp.Body, make([]byte, 1024)); err != nil {
			t.Fatal(err)
		}
		// The client leaves or the server stops.
		func() {
			if leave {
				defer func() { _ = resp.Body.Close() }()
			} else {
				defer stop()
			}
		}()
		select {
		case <-s.done:
		case <-t.Context().Done():
			t.Fatal("the request did not end")
		}
		if !leave {
			if _, err := io.Copy(io.Discard, resp.Body); err == nil {
				t.Errorf("the response of a stopped server ended")
			}
		}
	}
}
