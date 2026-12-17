package executor_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/executor"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// fakeBackend runs CreateFolder as the test says and fails the other operations.
type fakeBackend struct {
	volume.Backend
	create func(ctx context.Context, in volume.Folder) (string, error)
}

func (f fakeBackend) CreateFolder(ctx context.Context, in volume.Folder) (string, error) {
	return f.create(ctx, in)
}

func (fakeBackend) Close() error { return nil }

// stopper ends the context of Run from inside an operation.
type stopper struct{ cancel context.CancelFunc }

func (e *env) execWith(b volume.Backend, grace time.Duration) *executor.Executor {
	e.t.Helper()
	x, err := executor.New(executor.Options{
		StorageProxyID:  id(1),
		Volume:          volume.Location{Name: volumeName, Root: e.root},
		Backend:         b,
		Keys:            []storageproxy.Key{e.key},
		APIUID:          -1,
		APIGID:          -1,
		Retention:       48 * time.Hour,
		ShutdownTimeout: grace,
		Now:             func() time.Time { return *e.clock },
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return x
}

func TestAnOperationThatOutlivesTheShutdownTimeoutIsInterrupted(t *testing.T) {
	e := newEnv(t)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := stopper{cancel: cancel}
	x := e.execWith(fakeBackend{create: func(ctx context.Context, _ volume.Folder) (string, error) {
		stop.cancel()
		<-ctx.Done()
		return "", ctx.Err()
	}}, time.Millisecond)
	name := e.submit(e.key, createReq(2, 1))
	x.Run(parent, executor.Job{Name: name})
	s := e.mustState(name, storageproxy.StateFailed)
	if s.ErrorCode != storageproxy.CodeInterrupted {
		t.Errorf("error code = %q, want %q", s.ErrorCode, storageproxy.CodeInterrupted)
	}
}

func TestAnOperationThatFinishesInTheShutdownTimeoutSucceeds(t *testing.T) {
	e := newEnv(t)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := stopper{cancel: cancel}
	x := e.execWith(fakeBackend{create: func(ctx context.Context, _ volume.Folder) (string, error) {
		stop.cancel()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "project/done", nil
	}}, time.Minute)
	name := e.submit(e.key, createReq(2, 1))
	x.Run(parent, executor.Job{Name: name})
	if s := e.mustState(name, storageproxy.StateSucceeded); s.RelativePath != "project/done" {
		t.Errorf("relative path = %q", s.RelativePath)
	}
}

func TestARequestIsNotClaimedAfterTheStop(t *testing.T) {
	e := newEnv(t)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopper{cancel: cancel}.cancel()
	name := e.submit(e.key, createReq(2, 1))
	e.exec.Run(parent, executor.Job{Name: name})
	if s := e.state(name); s != nil {
		t.Errorf("a request got the state %+v after the stop", s)
	}
}

func TestRequestWithARunningStateIsNotRun(t *testing.T) {
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	fid, err := storageproxy.ParseFileName(name)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := storageproxy.SignState(e.key, storageproxy.OperationState{
		OperationID: fid.OperationID, Attempt: fid.Attempt, StorageProxyID: id(1), Volume: volumeName, State: storageproxy.StateRunning,
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := signed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := volume.PublishExclusive(e.dir(volume.StateDir), name, data); err != nil {
		t.Fatal(err)
	}
	e.run()
	e.mustState(name, storageproxy.StateRunning)
	if _, err := os.Lstat(filepath.Join(e.root, "project")); !os.IsNotExist(err) {
		t.Errorf("a request with a running state was run: %v", err)
	}
}

func TestCleanupKeepsTheStateWhenTheRequestCannotBeDeleted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root deletes in a directory it cannot write")
	}
	e := newEnv(t)
	name := e.submit(e.key, createReq(2, 1))
	e.run()
	e.mustState(name, storageproxy.StateSucceeded)
	requests := filepath.Join(e.root, ".bai", volume.RequestsDir)
	if err := os.Chmod(requests, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(requests, 0o700) }()
	*e.clock = time.Now().Add(49 * time.Hour)
	if err := e.exec.Cleanup(); err == nil {
		t.Fatal("Cleanup() did not fail when it could not delete the request")
	}
	if e.state(name) == nil {
		t.Error("the state file was deleted while its request file remained")
	}
}
