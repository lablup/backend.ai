package appproxy_traefik_plugin_go

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// shortTempDir keeps socket paths under the 104-byte limit of macOS.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// startWorker serves the worker's Unix socket API, answering check-token with status.
func startWorker(t *testing.T, status int, gotAuth *string) string {
	t.Helper()
	path := filepath.Join(shortTempDir(t), "m.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/c1/check-token" {
			*gotAuth = req.Header.Get("Authorization")
			rw.WriteHeader(status)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return path
}

func serve(t *testing.T, markerPath string, check bool) (int, bool) {
	t.Helper()
	config := CreateConfig()
	config.Id = "c1"
	config.LastUsedMarkerPath = markerPath
	config.CheckTokenRevocation = check
	reached := false
	next := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { reached = true })
	handler, err := New(context.Background(), next, config, "test")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer token")
	handler.ServeHTTP(rec, req)
	return rec.Code, reached
}

func TestCheckTokenRevocation(t *testing.T) {
	cases := []struct {
		name        string
		check       bool
		status      int
		wantCode    int
		wantReached bool
	}{
		{"token passes", true, http.StatusNoContent, http.StatusOK, true},
		{"revoked token is refused", true, http.StatusUnauthorized, http.StatusUnauthorized, false},
		{"worker error fails closed", true, http.StatusInternalServerError, http.StatusServiceUnavailable, false},
		{"check off skips the worker", false, http.StatusUnauthorized, http.StatusOK, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotAuth string
			code, reached := serve(t, startWorker(t, tc.status, &gotAuth), tc.check)
			if code != tc.wantCode || reached != tc.wantReached {
				t.Fatalf("got code %d reached %v, want %d %v", code, reached, tc.wantCode, tc.wantReached)
			}
			if tc.check && gotAuth != "Bearer token" {
				t.Fatalf("worker got Authorization %q", gotAuth)
			}
		})
	}
}

func TestCheckTokenRevocationWorkerUnreachable(t *testing.T) {
	code, reached := serve(t, filepath.Join(shortTempDir(t), "missing.sock"), true)
	if code != http.StatusServiceUnavailable || reached {
		t.Fatalf("got code %d reached %v", code, reached)
	}
}
