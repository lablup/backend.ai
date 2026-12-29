package storageproxyclient_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
)

// A call that times out is a state of the read, not an error of the Storage Proxy.
func TestReadFileTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	c, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: uuid.Must(uuid.NewV7()), Name: "sp", URL: srv.URL, Token: "t", RequesterUID: 1000, Volumes: []string{"vol1"},
	}}, &staticKeys{}, storageproxyclient.Options{Attempts: &storageproxyclient.MemoryAttempts{}, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ReadFile(t.Context(), vfolder.Folder{VolumeName: "vol1", VFolderID: newID()}, "m.yaml")
	if err != nil || got.State != vfolder.FileTimedOut {
		t.Errorf("%+v %v", got, err)
	}
}
