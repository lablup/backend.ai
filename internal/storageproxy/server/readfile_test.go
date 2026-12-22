package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// readFolderFile answers a regular file of the vfolder and refuses anything else.
func TestReadFolderFile(t *testing.T) {
	e := newEnv(t)
	folder := filepath.Join(e.root, "user", id(3).String(), id(2).String())
	if err := os.MkdirAll(filepath.Join(folder, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(e.root, "outside")
	for p, content := range map[string]string{
		filepath.Join(folder, "dir", "model.yaml"): "models: []",
		filepath.Join(folder, "full"):              strings.Repeat("a", 1<<20),
		filepath.Join(folder, "large"):             strings.Repeat("a", 1<<20+1),
		outside:                                    "secret",
	} {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"link": outside, "dirlink": filepath.Join(folder, "dir")} {
		if err := os.Symlink(target, filepath.Join(folder, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(folder, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := func(path string) map[string]any {
		return map[string]any{"volume": volumeName, "quota_scope_id": "user:" + id(3).String(), "vfolder_id": id(2), "path": path}
	}

	for path, size := range map[string]int{"dir/model.yaml": len("models: []"), "full": 1 << 20} {
		if w := e.post("/v1/folders/read-file", request(path)); w.Code != http.StatusOK || w.Body.Len() != size {
			t.Errorf("%s: status = %d, %d bytes", path, w.Code, w.Body.Len())
		}
	}
	const refused = "storage-proxy-file_read_bad-request"
	for path, code := range map[string]string{
		"none":                    "storage-proxy-file_read_not-found",
		"large":                   "storage-proxy-file-size_read_bad-request",
		"link":                    refused,
		"dirlink/model.yaml":      refused,
		"dir":                     refused,
		"fifo":                    refused,
		"../" + id(2).String():    refused,
		outside:                   refused,
		"dir/../../../../outside": refused,
	} {
		if w := e.post("/v1/folders/read-file", request(path)); w.Code == http.StatusOK || errorCode(t, w) != code {
			t.Errorf("%s: status = %d, body %s, want %s", path, w.Code, w.Body, code)
		}
	}
	other := request("full")
	other["vfolder_id"] = id(9)
	if w := e.post("/v1/folders/read-file", other); w.Code != http.StatusNotFound || errorCode(t, w) != "storage-proxy-folder_read_not-found" {
		t.Errorf("no folder: status = %d, body %s", w.Code, w.Body)
	}
	for _, auth := range []string{"", "Bearer wrong-token-0123456789"} {
		if w := e.call(http.MethodPost, "/v1/folders/read-file", auth, []byte(`{}`)); w.Code != http.StatusUnauthorized {
			t.Errorf("auth %q: status = %d", auth, w.Code)
		}
	}
}
