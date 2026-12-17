package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/app"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// hangingBackend is a vfs volume whose CreateFolder waits for its context.
type hangingBackend struct {
	volume.Backend
	started chan struct{}
}

func (h hangingBackend) CreateFolder(ctx context.Context, _ volume.Folder) (string, error) {
	close(h.started)
	<-ctx.Done()
	return "", ctx.Err()
}

// canceller ends a context from a callback.
type canceller struct{ cancel context.CancelFunc }

// closeNow closes c.
func closeNow(c io.Closer) { defer func() { _ = c.Close() }() }

func readState(t *testing.T, root, name string) (state, code string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".bai", "state", name))
	if err != nil {
		return "", ""
	}
	var s struct {
		State     string `json:"state"`
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s.State, s.ErrorCode
}

func TestAVolumeThatHangsDoesNotHoldTheRunnersOfAnother(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the scan interval")
	}
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	roots := map[string]string{"stuck": t.TempDir(), "fine": t.TempDir()}
	started := make(chan struct{})
	var opts app.WorkerOptions
	opts.SetBackend(func(v app.VolumeOptions) (volume.Backend, error) {
		b, err := volume.NewVFS(volume.VFSOptions{Name: v.Name, Root: v.Root, DataGID: os.Getgid()})
		if err != nil || v.Name != "stuck" {
			return b, err
		}
		return hangingBackend{Backend: b, started: started}, nil
	})
	opts.StorageProxyID = id(1)
	opts.Volumes = []app.VolumeOptions{
		{Location: volume.Location{Name: "stuck", Root: roots["stuck"]}},
		{Location: volume.Location{Name: "fine", Root: roots["fine"]}},
	}
	opts.Keys = []storageproxy.Key{key}
	opts.DataGID, opts.ExpectedUID, opts.APIUID, opts.APIGID = os.Getgid(), os.Getuid(), -1, -1
	opts.Concurrency = 1
	opts.ScanInterval = 10 * time.Millisecond
	opts.ShutdownTimeout = 50 * time.Millisecond
	w, err := app.NewWorker(opts)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for i, vol := range []string{"stuck", "fine"} {
		req := storageproxy.Request{
			OperationID: "create_folder:" + id(byte(10+i)).String(), Operation: storageproxy.OperationCreateFolder, Attempt: 1,
			StorageProxyID: id(1), Volume: vol, VFolderID: entity.NewID[entity.VFolderKind](id(byte(10 + i))),
			QuotaScopeID: "user:" + id(3).String(), RequesterUID: uint32(os.Getuid()), ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
		}
		signed, err := storageproxy.Sign(key, req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := signed.Encode()
		if err != nil {
			t.Fatal(err)
		}
		dir, err := volume.OpenDir(roots[vol], volume.RequestsDir)
		if err != nil {
			t.Fatal(err)
		}
		name := storageproxy.FileName(req.OperationID, 1)
		if _, err := volume.PublishExclusive(dir, name, data); err != nil {
			t.Fatal(err)
		}
		closeNow(dir)
		names[vol] = name
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop := canceller{cancel: cancel}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	<-started
	deadline := time.After(5 * time.Second)
	for {
		if st, _ := readState(t, roots["fine"], names["fine"]); st == string(storageproxy.StateSucceeded) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the request of the other volume did not run while one volume hangs")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if st, _ := readState(t, roots["stuck"], names["stuck"]); st != string(storageproxy.StateRunning) {
		t.Errorf("state of the hanging volume = %q, want running", st)
	}
	stop.cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end after the stop")
	}
	if st, code := readState(t, roots["stuck"], names["stuck"]); st != string(storageproxy.StateFailed) || code != storageproxy.CodeInterrupted {
		t.Errorf("state of the hanging volume after the stop = %q %q, want failed interrupted", st, code)
	}
}

func TestASecondWorkerOfAVolumeFailsAtStartup(t *testing.T) {
	s := newStack(t)
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.NewWorker(app.WorkerOptions{
		StorageProxyID: id(1),
		Volumes:        []app.VolumeOptions{{Location: volume.Location{Name: volumeName, Root: s.root}}},
		Keys:           []storageproxy.Key{key},
		DataGID:        os.Getgid(),
		ExpectedUID:    -1,
		APIUID:         -1,
		APIGID:         -1,
	})
	if err == nil {
		t.Fatal("a second worker of the volume started")
	}
}
