package storageproxyclient

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient/clienttest"
)

type oneKey struct{ key storageproxy.Key }

func (o oneKey) WorkerKeys(context.Context, uuid.UUID) ([]storageproxy.Key, error) {
	return []storageproxy.Key{o.key}, nil
}

func TestTheMemoryOfAnOperationEndsAtAFinalState(t *testing.T) {
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'a'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	server := clienttest.New(t, key)
	now := time.Unix(1_800_000_000, 0)
	server.SetClock(func() time.Time { return now })
	c, err := New([]Config{{ID: server.ID, Name: "sp", URL: server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume}}},
		oneKey{key}, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	memory := func() int {
		c.mu.Lock()
		defer c.mu.Unlock()
		return len(c.ops)
	}

	id := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	req := vfolder.FolderRequest{
		OperationID: vfolder.OperationID(vfolder.OperationCreateFolder, id),
		Folder:      vfolder.Folder{VolumeName: clienttest.Volume, QuotaScopeID: "user:" + uuid.Must(uuid.NewV7()).String(), VFolderID: id},
	}
	if _, err := c.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if n := memory(); n != 1 {
		t.Fatalf("memory after the request = %d, want 1", n)
	}
	query := []vfolder.OperationQuery{{ID: req.OperationID, Volume: clienttest.Volume}}
	server.SetState(key, server.State(req.OperationID, 1, storageproxy.StateRunning))
	if _, err := c.ListOperations(t.Context(), query); err != nil {
		t.Fatal(err)
	}
	if n := memory(); n != 1 {
		t.Fatalf("memory while running = %d, want 1", n)
	}
	done := server.State(req.OperationID, 1, storageproxy.StateSucceeded)
	done.RelativePath = "ab/cd/folder"
	server.SetState(key, done)
	if _, err := c.ListOperations(t.Context(), query); err != nil {
		t.Fatal(err)
	}
	if n := memory(); n != 0 {
		t.Errorf("memory after succeeded = %d, want 0", n)
	}

	failed := server.State(req.OperationID, 1, storageproxy.StateFailed)
	failed.ErrorCode = "quota_exceeded"
	server.SetState(key, failed)
	if _, err := c.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListOperations(t.Context(), query); err != nil {
		t.Fatal(err)
	}
	if n := memory(); n != 0 {
		t.Errorf("memory after a final failure = %d, want 0", n)
	}
}
