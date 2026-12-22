package clientserver_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const digits = "0123456789"

func (e *env) put(rel, body string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.folder, rel), []byte(body), 0o664); err != nil {
		e.t.Fatal(err)
	}
}

func contentURL(p string) string { return "/v1/files/content?" + url.Values{"path": {p}}.Encode() }

// get downloads p with the token in the header and the headers of extra.
func (e *env) get(p string, extra http.Header) *httptest.ResponseRecorder {
	e.t.Helper()
	h := http.Header{"Authorization": {"Bearer " + e.token()}}
	for k, v := range extra {
		h[k] = v
	}
	return e.do(http.MethodGet, contentURL(p), h, nil)
}

func TestDownload(t *testing.T) {
	e := newEnv(t)
	e.put("f.html", digits)
	e.put("empty", "")
	w := e.get("f.html", nil)
	h := w.Header()
	if w.Code != http.StatusOK || w.Body.String() != digits || h.Get("Content-Length") != "10" || h.Get("Accept-Ranges") != "bytes" {
		t.Errorf("whole: %d %q %v", w.Code, w.Body, h)
	}
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Disposition") != "attachment; filename=f.html" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "sandbox" || h.Get("Cache-Control") != "no-store" || h.Get("ETag") == "" || h.Get("Last-Modified") == "" {
		t.Errorf("headers: %v", h)
	}
	for r, c := range map[string]struct {
		status       int
		body, ranges string
	}{
		"bytes=2-4":     {http.StatusPartialContent, "234", "bytes 2-4/10"},
		"bytes=7-":      {http.StatusPartialContent, "789", "bytes 7-9/10"},
		"bytes=-2":      {http.StatusPartialContent, "89", "bytes 8-9/10"},
		"bytes=8-100":   {http.StatusPartialContent, "89", "bytes 8-9/10"},
		"bytes=10-":     {http.StatusRequestedRangeNotSatisfiable, "", "bytes */10"},
		"bytes=0-1,4-5": {http.StatusOK, digits, ""},
	} {
		w := e.get("f.html", http.Header{"Range": {r}})
		if w.Code != c.status || w.Header().Get("Content-Range") != c.ranges || (c.body != "" && w.Body.String() != c.body) {
			t.Errorf("%s: %d %q %q", r, w.Code, w.Header().Get("Content-Range"), w.Body)
		}
	}
	for _, r := range []string{"", "bytes=0-"} {
		header := http.Header{}
		if r != "" {
			header.Set("Range", r)
		}
		if w := e.get("empty", header); w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "0" {
			t.Errorf("empty with range %q: %d %v", r, w.Code, w.Header())
		}
	}
	head := e.do(http.MethodHead, contentURL("f.html"), http.Header{"Authorization": {"Bearer " + e.token()}}, nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "10" {
		t.Errorf("head: %d %v", head.Code, head.Header())
	}
}

func TestDownloadIfRange(t *testing.T) {
	e := newEnv(t)
	e.put("f", digits)
	first := e.get("f", nil).Header()
	for _, validator := range []string{first.Get("ETag"), first.Get("Last-Modified")} {
		if w := e.get("f", http.Header{"Range": {"bytes=5-"}, "If-Range": {validator}}); w.Code != http.StatusPartialContent || w.Body.String() != "56789" {
			t.Errorf("If-Range %s: %d %q", validator, w.Code, w.Body)
		}
	}
	e.put("f", "abcdefghijk")
	if w := e.get("f", http.Header{"Range": {"bytes=5-"}, "If-Range": {first.Get("ETag")}}); w.Code != http.StatusOK || w.Body.String() != "abcdefghijk" {
		t.Errorf("If-Range of a changed file: %d %q", w.Code, w.Body)
	}
}

func TestDownloadFileName(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"한글 이름.txt", `a "quoted"; name`, "line\nbreak"} {
		e.put(name, digits)
		value := e.get(name, nil).Header().Get("Content-Disposition")
		kind, params, err := mime.ParseMediaType(value)
		if err != nil || kind != "attachment" || params["filename"] != name || strings.ContainsAny(value, "\r\n") {
			t.Errorf("%q: Content-Disposition %q (%v)", name, value, err)
		}
	}
	if got := e.get("한글 이름.txt", nil).Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment; filename*=utf-8''%ED%95%9C") {
		t.Errorf("Content-Disposition %q", got)
	}
}

// captureLog sets the default logger to one that records every level until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &out
}

func TestQueryToken(t *testing.T) {
	e := newEnv(t)
	e.put("f", digits)
	log := captureLog(t)
	token := e.token()
	query := "&" + url.Values{"token": {token}}.Encode()
	bearer := http.Header{"Authorization": {"Bearer " + token}}
	var bodies strings.Builder
	do := func(what, target string, header http.Header, want int) {
		t.Helper()
		w := e.do(http.MethodGet, target, header, nil)
		expect(t, what, w.Code, want)
		if want != http.StatusOK {
			bodies.WriteString(w.Body.String())
			_ = w.Header().Write(&bodies)
		}
	}
	do("query token", contentURL("f")+query, http.Header{}, http.StatusOK)
	do("header token", contentURL("f"), bearer, http.StatusOK)
	do("both", contentURL("f")+query, bearer, http.StatusBadRequest)
	do("a header that is no bearer and a query token", contentURL("f")+query, http.Header{"Authorization": {"Basic x"}}, http.StatusBadRequest)
	do("two query tokens", contentURL("f")+query+query, http.Header{}, http.StatusBadRequest)
	do("a missing file", contentURL("none")+query, http.Header{}, http.StatusNotFound)
	do("no path", "/v1/files/content?"+query[1:], http.Header{}, http.StatusBadRequest)
	do("a path outside", contentURL("../x")+query, http.Header{}, http.StatusBadRequest)
	do("a bad token", contentURL("f")+query+"x", http.Header{}, http.StatusUnauthorized)
	// The query token is taken by the download of a file and of a zip.
	do("query token on the listing", "/v1/files?"+query[1:], http.Header{}, http.StatusUnauthorized)
	signature := token[strings.LastIndexByte(token, '.')+1:]
	if !strings.Contains(log.String(), "request") {
		t.Fatal("nothing was logged")
	}
	for what, text := range map[string]string{"log": log.String(), "responses": bodies.String()} {
		if strings.Contains(text, signature) {
			t.Errorf("the %s hold the token:\n%s", what, text)
		}
	}
}

func TestDownloadRefused(t *testing.T) {
	e := newEnv(t)
	e.mkdir("p")
	e.put("p/f", digits)
	e.put("other", digits)
	e.link(filepath.Join(e.outside, "secret"), "p/out")
	if err := unix.Mkfifo(filepath.Join(e.folder, "p", "fifo"), 0o664); err != nil {
		t.Fatal(err)
	}
	valid := e.claims
	for p, want := range map[string]int{
		"p": http.StatusBadRequest, ".": http.StatusBadRequest, "p/fifo": http.StatusBadRequest, "p/out": http.StatusBadRequest,
		"../x": http.StatusBadRequest, "/etc/passwd": http.StatusBadRequest, "p/../other": http.StatusBadRequest, "p/none": http.StatusNotFound,
	} {
		expect(t, p, e.get(p, nil).Code, want)
	}
	e.claims.PathPrefix = "p"
	expect(t, "inside the prefix", e.get("p/f", nil).Code, http.StatusOK)
	expect(t, "outside the prefix", e.get("other", nil).Code, http.StatusForbidden)
	e.claims = valid
	e.claims.Operations = []vfolder.FileOperation{vfolder.FileList}
	expect(t, "download not allowed", e.get("other", nil).Code, http.StatusForbidden)
	e.claims = valid
	e.claims.Exp = time.Now().Unix() - 1
	expect(t, "expired", e.get("other", nil).Code, http.StatusUnauthorized)
	e.claims = valid
	e.claims.VFolderID = "00000000-0000-0000-0000-000000000009"
	expect(t, "another vfolder", e.get("other", nil).Code, http.StatusNotFound)
}

func TestRelativePathOfTheToken(t *testing.T) {
	e := newEnv(t)
	e.put("f", "assembled")
	stored := filepath.Join(e.root, "ab", "cd")
	if err := os.MkdirAll(stored, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stored, "f"), []byte("stored"), 0o664); err != nil {
		t.Fatal(err)
	}
	if w := e.get("f", nil); w.Body.String() != "assembled" {
		t.Errorf("without the claim: %d %q", w.Code, w.Body)
	}
	e.claims.RelativePath = "ab/cd"
	if w := e.get("f", nil); w.Body.String() != "stored" {
		t.Errorf("with the claim: %d %q", w.Code, w.Body)
	}
	if w := e.list(".", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"size":6`) {
		t.Errorf("list: %d %s", w.Code, w.Body)
	}
	for _, rel := range []string{"..", "../..", "/etc", "ab/../../x"} {
		e.claims.RelativePath = rel
		expect(t, "download "+rel, e.get("f", nil).Code, http.StatusBadRequest)
		expect(t, "list "+rel, e.list(".", "").Code, http.StatusBadRequest)
	}
}

func TestDownloadCORS(t *testing.T) {
	e := newEnv(t)
	e.put("f", digits)
	w := e.do(http.MethodOptions, "/v1/files/content", http.Header{"Origin": {origin}, "Access-Control-Request-Method": {"GET"}}, nil)
	if allowed := w.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(allowed, "Range") || !strings.Contains(allowed, "If-Range") {
		t.Errorf("preflight: %v", w.Header())
	}
	exposed := e.get("f", http.Header{"Origin": {origin}}).Header().Get("Access-Control-Expose-Headers")
	for _, name := range []string{"Content-Disposition", "Content-Range", "ETag"} {
		if !strings.Contains(exposed, name) {
			t.Errorf("exposed %q has no %s", exposed, name)
		}
	}
}

// smallBuffers makes the send buffer of every accepted connection small, so a write waits for the
// client.
type smallBuffers struct{ net.Listener }

const socketBuffer = 64 << 10

func (l smallBuffers) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tcp, ok := c.(*net.TCPConn); ok {
		if err := tcp.SetWriteBuffer(socketBuffer); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// largeFile is a server of a large file.
type largeFile struct {
	srv   *httptest.Server
	token string
	// stop ends the context of the server, as its stop does.
	stop context.CancelFunc
}

// serveFile serves a file `large` of size bytes with the idle timeout.
func serveFile(t *testing.T, size int64, idle time.Duration) largeFile {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	e := newEnv(t)
	e.put("large", "")
	if err := os.Truncate(filepath.Join(e.folder, "large"), size); err != nil {
		t.Fatal(err)
	}
	h, err := clientserver.New(clientserver.Options{
		Volumes: []volume.Location{{Name: volumeName, Root: e.root}},
		Keys:    vfolder.FileTokenKeys{Name: proxyName, Keys: map[string][]byte{"v1": e.key}},
		// The response deadline is shorter than every transfer, which it does not limit.
		ResponseWriteTimeout: time.Millisecond, TransferIdleTimeout: idle,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h.Routes())
	srv.Listener = smallBuffers{srv.Listener}
	srv.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	srv.Start()
	t.Cleanup(srv.Close)
	return largeFile{srv: srv, token: e.token(), stop: stop}
}

// largeDownload is the download of a large file that is being sent.
type largeDownload struct {
	resp *http.Response
	stop context.CancelFunc
}

// serveLarge serves a file of size bytes with the idle timeout and starts its download, read with a
// small receive buffer.
func serveLarge(t *testing.T, size int64, idle time.Duration) largeDownload {
	t.Helper()
	l := serveFile(t, size, idle)
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if tcp, ok := c.(*net.TCPConn); ok && err == nil {
			err = tcp.SetReadBuffer(socketBuffer)
		}
		return c, err
	}}
	t.Cleanup(transport.CloseIdleConnections)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.srv.URL+contentURL("large"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+l.token)
	resp, err := (&http.Client{Transport: transport, Timeout: time.Minute}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return largeDownload{resp: resp, stop: l.stop}
}

// pause waits for d, which makes the client slow.
func pause(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-time.After(d):
	case <-t.Context().Done():
	}
}

// A client that reads slowly for longer than the idle timeout gets the whole file.
func TestSlowDownloadIsNotCut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a deadline")
	}
	const size, chunk = 8 << 20, 256 << 10
	resp := serveLarge(t, size, 500*time.Millisecond).resp
	start := time.Now()
	var read int64
	for {
		n, err := io.CopyN(io.Discard, resp.Body, chunk)
		read += n
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("after %d bytes and %s: %v", read, time.Since(start), err)
		}
		pause(t, 40*time.Millisecond)
	}
	if took := time.Since(start); read != size || took < time.Second {
		t.Errorf("read %d of %d bytes in %s", read, size, took)
	}
}

// A client that stops reading is cut after the idle timeout.
func TestStalledDownloadIsCut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a deadline")
	}
	const size = 32 << 20
	resp := serveLarge(t, size, 200*time.Millisecond).resp
	pause(t, time.Second)
	n, err := io.Copy(io.Discard, resp.Body)
	if err == nil || n >= size {
		t.Errorf("read %d of %d bytes: %v", n, size, err)
	}
}

// A client that does not read does not delay the shutdown, though the idle timeout is long.
func TestStalledDownloadDoesNotDelayTheShutdown(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the write to block")
	}
	l := serveFile(t, 32<<20, time.Minute)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", l.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if tcp, ok := conn.(*net.TCPConn); ok {
		if err := tcp.SetReadBuffer(socketBuffer); err != nil {
			t.Fatal(err)
		}
	}
	// The request is sent and nothing of the response is read.
	if _, err := io.WriteString(conn, "GET "+contentURL("large")+" HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer "+l.token+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	pause(t, 500*time.Millisecond)
	l.stop()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if err := l.srv.Config.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown after %s: %v", time.Since(start), err)
	}
}

// A download ends when the context of the server does, as at its stop.
func TestDownloadStopsWithTheServer(t *testing.T) {
	const size = 32 << 20
	d := serveLarge(t, size, time.Minute)
	d.stop()
	n, err := io.Copy(io.Discard, d.resp.Body)
	if err == nil || n >= size {
		t.Errorf("read %d of %d bytes: %v", n, size, err)
	}
}
