package app_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	proxyvolume "github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// readEnv is a Storage Proxy of one volume with one vfolder, and the Reader of it.
type readEnv struct {
	reader *vfolderservice.Reader
	folder vfolder.Folder
	root   string
	url    string
	// tokens are the Authorization headers the proxy got.
	tokens []string
	ctx    context.Context
}

func newReader(t *testing.T, address, key string, o vfolderservice.ReaderOptions) *vfolderservice.Reader {
	t.Helper()
	proxies, err := vfolderservice.NewRegistry(vfolderservice.Config{Proxies: map[string]vfolderservice.Proxy{
		"p": {ClientAPI: address, Volumes: []string{"vol", "other"}, ActiveKID: "k", Keys: map[string]string{"k": key}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := vfolderservice.NewReader(vfolderservice.ReaderDeps{Proxies: proxies}, o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newReadEnv(t *testing.T) *readEnv {
	t.Helper()
	secret := []byte(strings.Repeat("s", vfolder.MinFileTokenKeyBytes))
	e := &readEnv{root: t.TempDir()}
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	e.ctx = requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
	handler, err := clientserver.New(clientserver.Options{
		Volumes: []proxyvolume.Location{{Name: "vol", Root: e.root}},
		Keys:    vfolder.FileTokenKeys{Name: "p", Keys: map[string][]byte{"k": secret}},
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := handler.Routes()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.tokens = append(e.tokens, r.Header.Get("Authorization"))
		if strings.Contains(r.URL.RawQuery, "token") {
			t.Errorf("the token is in the address: %s", r.URL)
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	e.url = server.URL
	e.reader = newReader(t, server.URL, base64.StdEncoding.EncodeToString(secret), vfolderservice.ReaderOptions{MaxBytes: 16})
	scope := uuid.Must(uuid.NewV7())
	e.folder = vfolder.Folder{
		VolumeName: "vol", QuotaScopeID: "user:" + scope.String(), VFolderID: entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7())),
		RelativePath: "f",
	}
	for name, content := range map[string]string{"a.yaml": "models: []", "b.yaml": "secret", "big": strings.Repeat("x", 17), "dir/c": "c"} {
		full := filepath.Join(e.root, "f", name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func TestReaderReadsOneFile(t *testing.T) {
	t.Parallel()
	e := newReadEnv(t)
	for path, want := range map[string]vfolder.FileState{
		"a.yaml": vfolder.FileRead, "none": vfolder.FileMissing, "dir": vfolder.FileRefused, "big": vfolder.FileTooLarge,
		"../a": vfolder.FileRefused, "/a.yaml": vfolder.FileRefused, ".": vfolder.FileRefused,
	} {
		got, err := e.reader.ReadFile(e.ctx, e.folder, path)
		if err != nil || got.State != want {
			t.Errorf("%s: %+v, %v, want %s", path, got, err, want)
		}
		for _, sent := range e.tokens {
			if strings.Contains(got.Reason, strings.TrimPrefix(sent, "Bearer ")) {
				t.Errorf("%s: the reason holds a token", path)
			}
		}
	}
}

// The token of a read reads the file it was made for and nothing else.
func TestReaderTokenReadsItsFileOnly(t *testing.T) {
	t.Parallel()
	e := newReadEnv(t)
	if _, err := e.reader.ReadFile(e.ctx, e.folder, "a.yaml"); err != nil {
		t.Fatal(err)
	}
	sent := e.tokens[0]
	for _, c := range []struct {
		method, address string
		want            int
	}{
		{http.MethodGet, "/v1/files/content?path=a.yaml", http.StatusOK},
		{http.MethodGet, "/v1/files/content?path=b.yaml", http.StatusForbidden},
		{http.MethodGet, "/v1/files", http.StatusForbidden},
		{http.MethodDelete, "/v1/files?path=a.yaml", http.StatusForbidden},
	} {
		req, err := http.NewRequestWithContext(t.Context(), c.method, e.url+c.address, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", sent)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.address, res.StatusCode, c.want)
		}
	}
}

func TestReaderFailsWhenTheProxyCannotServe(t *testing.T) {
	t.Parallel()
	e := newReadEnv(t)
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", vfolder.MinFileTokenKeyBytes)))
	elsewhere := e.folder
	elsewhere.VolumeName = "nowhere"
	unserved := e.folder
	unserved.VolumeName = "other"
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	t.Cleanup(target.Close)
	redirect := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	t.Cleanup(redirect.Close)
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	t.Cleanup(failing.Close)
	stopped := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stopped:
		}
	}))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(stopped) })
	elsewhereServer := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(elsewhereServer.Close)
	short := vfolderservice.ReaderOptions{Timeout: 50 * time.Millisecond}
	for name, c := range map[string]struct {
		reader *vfolderservice.Reader
		folder vfolder.Folder
	}{
		"no proxy of the volume":      {e.reader, elsewhere},
		"a volume the proxy has not":  {e.reader, unserved},
		"another key":                 {newReader(t, e.url, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("z", 32))), short), e.folder},
		"a redirect":                  {newReader(t, redirect.URL, key, short), e.folder},
		"a server error":              {newReader(t, failing.URL, key, short), e.folder},
		"no answer in time":           {newReader(t, hanging.URL, key, short), e.folder},
		"nothing listens":             {newReader(t, "http://127.0.0.1:1", key, short), e.folder},
		"a 404 that is no file state": {newReader(t, elsewhereServer.URL, key, short), e.folder},
	} {
		got, err := c.reader.ReadFile(e.ctx, c.folder, "a.yaml")
		if err == nil {
			t.Errorf("%s: %+v, want an error", name, got)
			continue
		}
		if strings.Contains(err.Error(), "eyJ") {
			t.Errorf("%s: the error holds a token: %v", name, err)
		}
	}
	if followed {
		t.Error("a redirect was followed")
	}
}
