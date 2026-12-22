package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/app"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	token      = "component-token-0123456789"
	volumeName = "vol1"
)

func id(n byte) uuid.UUID {
	return uuid.UUID{0, 0, 0, 0, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, n}
}

type stack struct {
	t      *testing.T
	root   string
	key    storageproxy.Key
	api    *httptest.Server
	a      *app.API
	worker *app.Worker
}

func newStack(t *testing.T) *stack {
	t.Helper()
	root := t.TempDir()
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	vols := []volume.Location{{Name: volumeName, Root: root}}
	w, err := app.NewWorker(app.WorkerOptions{
		StorageProxyID: id(1),
		Volumes:        []app.VolumeOptions{{Location: vols[0]}},
		Keys:           []storageproxy.Key{key},
		DataGID:        os.Getgid(),
		ExpectedUID:    os.Getuid(),
		APIUID:         -1,
		APIGID:         -1,
		ScanInterval:   10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	a, err := app.NewAPI(app.APIOptions{StorageProxyID: id(1), Volumes: vols, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	return &stack{t: t, root: root, key: key, api: srv, a: a, worker: w}
}

func (s *stack) post(path string, v any) (int, []byte) {
	s.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		s.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, s.api.URL+path, bytes.NewReader(b))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		s.t.Fatal(err)
	}
	return resp.StatusCode, buf.Bytes()
}

func (s *stack) sign(r storageproxy.Request) storageproxy.SignedRequest {
	s.t.Helper()
	r.StorageProxyID, r.Volume = id(1), volumeName
	r.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()
	signed, err := storageproxy.Sign(s.key, r)
	if err != nil {
		s.t.Fatal(err)
	}
	return signed
}

// operation reads the state of the operation through the api and verifies it as the Manager worker does.
func (s *stack) operation(opID string, attempt int) *storageproxy.OperationState {
	s.t.Helper()
	code, body := s.post("/v1/operations/search", map[string]any{"operation_ids": []string{opID}})
	if code != http.StatusOK {
		s.t.Fatalf("search: status %d, body %s", code, body)
	}
	var out struct {
		Operations []json.RawMessage `json:"operations"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		s.t.Fatal(err)
	}
	if len(out.Operations) == 0 {
		return nil
	}
	v, err := storageproxy.NewVerifier([]storageproxy.Key{s.key}, storageproxy.Options{})
	if err != nil {
		s.t.Fatal(err)
	}
	st, err := v.VerifyState(out.Operations[0], storageproxy.ExpectedState{
		FileID: storageproxy.FileID{OperationID: opID, Attempt: attempt}, StorageProxyID: id(1), Volume: volumeName,
	})
	if err != nil {
		s.t.Fatalf("state: %v (%s)", err, out.Operations[0])
	}
	return &st
}

func (s *stack) pass() {
	s.t.Helper()
	if err := s.worker.Pass(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

func TestCreateAndPurgeThroughTheApiAndTheWorker(t *testing.T) {
	s := newStack(t)
	vf := entity.NewID[entity.VFolderKind](id(2))
	create := s.sign(storageproxy.Request{
		OperationID: "create_folder:" + id(2).String(), Operation: storageproxy.OperationCreateFolder, Attempt: 1,
		VFolderID: vf, QuotaScopeID: "user:" + id(3).String(), RequesterUID: uint32(os.Getuid()),
	})
	if code, body := s.post("/v1/folders", create); code != http.StatusAccepted {
		t.Fatalf("create: status %d, body %s", code, body)
	}
	if st := s.operation(create.OperationID, 1); st != nil {
		t.Fatalf("a state before the worker ran: %+v", st)
	}
	s.pass()
	st := s.operation(create.OperationID, 1)
	if st == nil || st.State != storageproxy.StateSucceeded {
		t.Fatalf("state = %+v, want succeeded", st)
	}
	want := "user/" + id(3).String() + "/" + id(2).String()
	if st.RelativePath != want {
		t.Fatalf("relative path = %q, want %q", st.RelativePath, want)
	}
	info, err := os.Lstat(filepath.Join(s.root, st.RelativePath))
	if err != nil {
		t.Fatal(err)
	}
	if uid, gid := volume.Owner(info); int(uid) != os.Getuid() || int(gid) != os.Getgid() || info.Mode() != os.ModeDir|os.ModeSetgid|0o775 {
		t.Errorf("folder = %v owned by %d:%d", info.Mode(), uid, gid)
	}
	// The same request again: accepted, and still one directory.
	if code, body := s.post("/v1/folders", create); code != http.StatusAccepted {
		t.Fatalf("create again: status %d, body %s", code, body)
	}
	s.pass()
	if entries, err := os.ReadDir(filepath.Join(s.root, "user", id(3).String())); err != nil || len(entries) != 2 {
		t.Errorf("directories = %v (%v), want one and the staging directory", entries, err)
	}

	purge := s.sign(storageproxy.Request{
		OperationID: "purge_folder:" + id(2).String(), Operation: storageproxy.OperationPurgeFolder, Attempt: 1,
		VFolderID: vf, Path: st.RelativePath,
	})
	if code, body := s.post("/v1/folders/purge", purge); code != http.StatusAccepted {
		t.Fatalf("purge: status %d, body %s", code, body)
	}
	s.pass()
	if st := s.operation(purge.OperationID, 1); st == nil || st.State != storageproxy.StateSucceeded {
		t.Fatalf("purge state = %+v, want succeeded", st)
	}
	if _, err := os.Lstat(filepath.Join(s.root, want)); !os.IsNotExist(err) {
		t.Errorf("the folder remains: %v", err)
	}
	// The pass wrote the heartbeat the api answers with once it reads it.
	s.a.RefreshHeartbeats()
	code, body := s.post("/v1/operations/search", map[string]any{"operation_ids": []string{purge.OperationID}})
	if code != http.StatusOK || bytes.Contains(body, []byte("1970-01-01")) {
		t.Errorf("heartbeat missing from %s", body)
	}
}

func TestRequestWithAWrongHMACThroughTheApiIsNotRun(t *testing.T) {
	s := newStack(t)
	create := s.sign(storageproxy.Request{
		OperationID: "create_folder:" + id(2).String(), Operation: storageproxy.OperationCreateFolder, Attempt: 1,
		VFolderID: entity.NewID[entity.VFolderKind](id(2)), QuotaScopeID: "user:" + id(3).String(), RequesterUID: uint32(os.Getuid()),
	})
	create.Limit = 5 // the body changed after it was signed
	if code, body := s.post("/v1/folders", create); code != http.StatusAccepted {
		t.Fatalf("status %d, body %s", code, body)
	}
	s.pass()
	st := s.operation(create.OperationID, 1)
	if st == nil || st.State != storageproxy.StateFailed || st.ErrorCode != storageproxy.CodeBadSignature {
		t.Fatalf("state = %+v, want failed with %s", st, storageproxy.CodeBadSignature)
	}
	if _, err := os.Lstat(filepath.Join(s.root, "user")); !os.IsNotExist(err) {
		t.Errorf("the request was run: %v", err)
	}
}

// TestRunLoop runs the routines of the worker with real timers.
func TestRunLoop(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the scan interval")
	}
	s := newStack(t)
	done := make(chan error, 1)
	defer func() {
		if err := <-done; err != nil {
			t.Errorf("Run() error = %v", err)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { done <- s.worker.Run(ctx) }()
	create := s.sign(storageproxy.Request{
		OperationID: "create_folder:" + id(2).String(), Operation: storageproxy.OperationCreateFolder, Attempt: 1,
		VFolderID: entity.NewID[entity.VFolderKind](id(2)), QuotaScopeID: "user:" + id(3).String(), RequesterUID: uint32(os.Getuid()),
	})
	if code, body := s.post("/v1/folders", create); code != http.StatusAccepted {
		t.Fatalf("status %d, body %s", code, body)
	}
	deadline := time.After(5 * time.Second)
	for {
		if st := s.operation(create.OperationID, 1); st != nil && st.State == storageproxy.StateSucceeded {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the worker did not run the request")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestConfigFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tokenFile := write("token", token+"\n")
	keyFile := write("keys.json", `{"keys":[{"version":2,"key":"`+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'z'}, 32))+`"}]}`)
	cfg := write("config.json", `{
		"storage_proxy_id": "`+id(1).String()+`",
		"volumes": [{"name": "vol1", "root": "`+dir+`"}],
		"files": {"max_request_ttl": "30m"},
		"api": {"listen_addr": "127.0.0.1:0", "component_token_file": "`+tokenFile+`"},
		"worker": {"data_gid": 100, "key_set_file": "`+keyFile+`", "concurrency": 2, "scan_interval": "250ms", "retention": "72h", "upload_retention": "36h"}
	}`)
	f, err := app.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ao, err := f.APIOptions()
	if err != nil || ao.Token != token || ao.Files.MaxRequestTTL != 30*time.Minute || len(ao.Volumes) != 1 {
		t.Errorf("api options = %+v (%v)", ao, err)
	}
	wo, err := f.WorkerOptions()
	if err != nil || wo.DataGID != 100 || wo.Concurrency != 2 || wo.ScanInterval != 250*time.Millisecond || wo.Retention != 72*time.Hour ||
		wo.UploadRetention != 36*time.Hour || wo.ExpectedUID != -1 || len(wo.Keys) != 1 || wo.Keys[0].Version() != 2 {
		t.Errorf("worker options = %+v (%v)", wo, err)
	}
	if _, err := app.ReadFile(write("unknown.json", `{"nope": 1}`)); err == nil {
		t.Error("an unknown field is accepted")
	}
	noKeys, err := app.ReadFile(write("nokey.json", `{"worker": {"data_gid": 1}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noKeys.WorkerOptions(); err == nil {
		t.Error("a worker without a key set file is accepted")
	}
}

func TestWorkerRefusesAnotherUID(t *testing.T) {
	root := t.TempDir()
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.NewWorker(app.WorkerOptions{
		StorageProxyID: id(1),
		Volumes:        []app.VolumeOptions{{Location: volume.Location{Name: volumeName, Root: root}}},
		Keys:           []storageproxy.Key{key},
		ExpectedUID:    os.Getuid() + 1,
		APIUID:         -1,
		APIGID:         -1,
	})
	if err == nil {
		t.Fatal("a worker of another uid started")
	}
}

func TestAPassDeletesTheExpiredUploadsAlone(t *testing.T) {
	s := newStack(t)
	dir := filepath.Join(s.root, "user", id(2).String(), volume.StagingDir)
	if err := os.MkdirAll(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	stem := id(3).String() + "." + strings.Repeat("0", 31)
	old, fresh := filepath.Join(dir, stem+"1.data"), filepath.Join(dir, stem+"2.data")
	// The default retention period is 24 hours.
	for name, age := range map[string]time.Duration{old: 25 * time.Hour, fresh: 23 * time.Hour} {
		if err := os.WriteFile(name, []byte("x"), 0o664); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(name, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.worker.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(old); err == nil {
		t.Error("the expired upload stays")
	}
	if _, err := os.Lstat(fresh); err != nil {
		t.Errorf("the upload within the period: %v", err)
	}
}

func TestUploadRetentionOption(t *testing.T) {
	o := app.WorkerOptions{Volumes: []app.VolumeOptions{{Location: volume.Location{Name: volumeName, Root: t.TempDir()}}}}
	got, err := o.Complete()
	if err != nil || got.UploadRetention != 24*time.Hour {
		t.Errorf("retention = %s, %v, want 24h", got.UploadRetention, err)
	}
	o.UploadRetention = -time.Hour
	if _, err := o.Complete(); err == nil {
		t.Error("a negative retention is accepted")
	}
}
