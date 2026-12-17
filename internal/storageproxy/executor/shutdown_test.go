package executor_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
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

// closeNow closes c.
func closeNow(c io.Closer) { defer func() { _ = c.Close() }() }

// stopper ends the context of Run from inside an operation.
type stopper struct{ cancel context.CancelFunc }

func (e *env) execWith(b volume.Backend, edit ...func(*executor.Options)) *executor.Executor {
	e.t.Helper()
	o := executor.Options{
		StorageProxyID: id(1),
		Volume:         volume.Location{Name: volumeName, Root: e.root},
		Backend:        b,
		Keys:           []storageproxy.Key{e.key},
		APIUID:         -1,
		APIGID:         -1,
		Retention:      48 * time.Hour,
		Now:            func() time.Time { return *e.clock },
	}
	for _, f := range edit {
		f(&o)
	}
	x, err := executor.New(o)
	if err != nil {
		e.t.Fatal(err)
	}
	return x
}

func TestAnOperationThatOutlivesTheShutdownTimeoutIsInterrupted(t *testing.T) {
	e := newEnv(t)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	op, cancelOp := context.WithCancel(context.Background())
	defer cancelOp()
	ender := stopper{cancel: cancelOp}
	stop := stopper{cancel: cancel}
	x := e.execWith(fakeBackend{create: func(ctx context.Context, _ volume.Folder) (string, error) {
		stop.cancel()
		ender.cancel()
		<-ctx.Done()
		return "", ctx.Err()
	}})
	name := e.submit(e.key, createReq(2, 1))
	x.Run(parent, op, executor.Job{Name: name})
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
	}})
	name := e.submit(e.key, createReq(2, 1))
	x.Run(parent, context.Background(), executor.Job{Name: name})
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
	e.exec.Run(parent, context.Background(), executor.Job{Name: name})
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

func TestAStopLogsOneLineForTheRequestsLeft(t *testing.T) {
	e := newEnv(t)
	var logs bytes.Buffer
	x := e.execWith(fakeBackend{}, func(o *executor.Options) { o.Log = slog.New(slog.NewTextHandler(&logs, nil)) })
	for n := byte(2); n < 5; n++ {
		e.submit(e.key, createReq(n, 1))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopper{cancel: cancel}.cancel()
	if err := x.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(logs.String(), "\n"); got != 1 {
		t.Errorf("%d log lines after the stop, want 1: %s", got, logs.String())
	}
}

func TestASecondExecutorOfAVolumeCannotInit(t *testing.T) {
	e := newEnv(t)
	second := e.execWith(fakeBackend{})
	if err := second.Init(); err == nil {
		closeNow(second)
		t.Fatal("a second Init succeeded while the first executor holds the lock")
	}
	closeNow(e.exec)
	if err := second.Init(); err != nil {
		t.Fatalf("Init() after the release = %v", err)
	}
	closeNow(second)
}
