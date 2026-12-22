package app_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/storageproxy/app"
)

// Neither listener serves a path of the other.
func TestListenersServeTheirOwnPaths(t *testing.T) {
	s := newStack(t)
	status := func(h http.Handler, method, path string) int {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, p := range []struct{ method, path string }{
		{http.MethodPost, "/v1/folders"},
		{http.MethodPost, "/v1/folders/clone"},
		{http.MethodPost, "/v1/folders/purge"},
		{http.MethodPost, "/v1/user-directories"},
		{http.MethodPost, "/v1/operations/search"},
		{http.MethodPost, "/v1/usage/refresh"},
		{http.MethodGet, "/v1/heartbeat"},
	} {
		if got := status(s.a.ClientHandler(), p.method, p.path); got != http.StatusNotFound {
			t.Errorf("client listener %s %s: %d", p.method, p.path, got)
		}
	}
	for _, p := range []struct{ method, path string }{
		{http.MethodGet, "/v1/files"},
		{http.MethodDelete, "/v1/files"},
		{http.MethodPost, "/v1/files/mkdir"},
		{http.MethodPost, "/v1/files/rename"},
	} {
		if got := status(s.a.Handler(), p.method, p.path); got != http.StatusNotFound {
			t.Errorf("worker listener %s %s: %d", p.method, p.path, got)
		}
	}
}

func TestFileTokenKeyConfig(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'k'}, 32))
	good := write("good.json", `{"name":"proxy-a","keys":{"v1":"`+key+`"}}`)
	if k, err := app.ReadFileTokenKeys(good); err != nil || k.Name != "proxy-a" || len(k.Keys["v1"]) != 32 {
		t.Fatalf("keys = %v (%v)", k, err)
	}
	short := base64.StdEncoding.EncodeToString([]byte("short"))
	for name, content := range map[string]string{
		"no name":       `{"keys":{"v1":"` + key + `"}}`,
		"no key":        `{"name":"proxy-a","keys":{}}`,
		"short key":     `{"name":"proxy-a","keys":{"v1":"` + short + `"}}`,
		"unknown field": `{"name":"proxy-a","keys":{"v1":"` + key + `"},"x":1}`,
	} {
		_, err := app.ReadFileTokenKeys(write("bad.json", content))
		if err == nil || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", name, err)
		}
	}
	o, err := app.APIOptions{}.Complete()
	if err != nil || o.ClientListenAddr != "127.0.0.1:6021" || o.ListenAddr != "127.0.0.1:6022" {
		t.Errorf("defaults = %q %q (%v)", o.ClientListenAddr, o.ListenAddr, err)
	}
}
