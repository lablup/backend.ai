package app_test

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/server"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
)

// noWorkerKeys is the key source of a Client that only reads files, which signs no request.
type noWorkerKeys struct{}

func (noWorkerKeys) WorkerKeys(context.Context, uuid.UUID) ([]storageproxy.Key, error) {
	return nil, nil
}

// ReadFile against the Storage Proxy api: each answer is told apart.
func TestReadFile(t *testing.T) {
	t.Parallel()
	const token = "component-token-0123456789"
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	proxy := uuid.Must(uuid.NewV7())
	h, err := server.New(server.Options{StorageProxyID: proxy, Volumes: []volume.Location{{Name: "vol1", Root: root}}, Token: token, MaxReadFile: 4})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)
	for name, content := range map[string]string{"small": "abcd", "large": "abcde"} {
		if err := os.MkdirAll(filepath.Join(root, "f"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "f", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := func(url, token string) *storageproxyclient.Client {
		c, err := storageproxyclient.New([]storageproxyclient.Config{{
			ID: proxy, Name: "sp", URL: url, Token: token, RequesterUID: 1000, Volumes: []string{"vol1", "vol2"},
		}}, noWorkerKeys{}, storageproxyclient.Options{Attempts: &storageproxyclient.MemoryAttempts{}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	f := vfolder.Folder{VolumeName: "vol1", QuotaScopeID: "project:" + uuid.Must(uuid.NewV7()).String(), VFolderID: entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7())), RelativePath: "f"}
	c := client(srv.URL, token)
	for path, want := range map[string]vfolder.FileState{
		"small": vfolder.FileRead, "large": vfolder.FileTooLarge, "none": vfolder.FileMissing, "..": vfolder.FileRefused,
	} {
		got, err := c.ReadFile(t.Context(), f, path)
		if err != nil || got.State != want || (want == vfolder.FileRead) != (string(got.Data) == "abcd") {
			t.Errorf("%s: %+v %v, want %s", path, got, err, want)
		}
	}
	low, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: proxy, Name: "sp", URL: srv.URL, Token: token, RequesterUID: 1000, Volumes: []string{"vol1"},
	}}, noWorkerKeys{}, storageproxyclient.Options{Attempts: &storageproxyclient.MemoryAttempts{}, MaxResponseBytes: 3})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := low.ReadFile(t.Context(), f, "small"); err != nil || got.State != vfolder.FileTooLarge {
		t.Errorf("over the limit of the client: %+v %v", got, err)
	}
	gone := f
	gone.RelativePath = "gone"
	if got, err := c.ReadFile(t.Context(), gone, "small"); err != nil || got.State != vfolder.FileUnavailable {
		t.Errorf("no folder: %+v %v", got, err)
	}
	other := f
	other.VolumeName = "vol2"
	for name, err := range map[string]error{
		"volume not served": readError(t, c, other),
		"wrong token":       readError(t, client(srv.URL, "wrong-token-0123456789"), f),
		"no server":         readError(t, client("http://127.0.0.1:1", token), f),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func readError(t *testing.T, c *storageproxyclient.Client, f vfolder.Folder) error {
	t.Helper()
	_, err := c.ReadFile(t.Context(), f, "small")
	return err
}
