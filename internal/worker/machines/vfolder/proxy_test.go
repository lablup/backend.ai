package vfoldermachine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

const (
	testVolume = "vol1"
	testToken  = "component-token"
	testPath   = "ab/cd/folder"
)

func testNow() time.Time { return time.Unix(1_800_000_000, 0) }

func mustKey(t *testing.T, version int, fill byte) storageproxy.Key {
	t.Helper()
	k, err := storageproxy.NewKey(version, bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type staticKeys struct {
	keys  []storageproxy.Key
	calls int
}

func (s *staticKeys) WorkerKeys(context.Context, uuid.UUID) ([]storageproxy.Key, error) {
	s.calls++
	return s.keys, nil
}

// storageProxyServer is the Storage Proxy api: it checks the component token and every request
// with the worker keys as the Storage Proxy worker does, keeps the request files by name, and
// answers the states the test sets.
type storageProxyServer struct {
	t        *testing.T
	srv      *httptest.Server
	id       uuid.UUID
	verifier *storageproxy.Verifier
	signer   storageproxy.Key

	mu       sync.Mutex
	down     bool
	files    map[string][]byte
	requests []storageproxy.Request
	states   map[string][]byte
}

func newStorageProxyServer(t *testing.T, keys ...storageproxy.Key) *storageProxyServer {
	t.Helper()
	v, err := storageproxy.NewVerifier(keys, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &storageProxyServer{
		t: t, id: uuid.Must(uuid.NewV7()), verifier: v, signer: keys[len(keys)-1],
		files: map[string][]byte{}, states: map[string][]byte{},
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"type": "about:blank", "title": http.StatusText(status), "error_code": code, "msg": "problem " + code})
}

func (s *storageProxyServer) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		problem(w, http.StatusServiceUnavailable, "storage-proxy-service_read_unavailable")
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		problem(w, http.StatusUnauthorized, "storage-proxy-token_read_unauthorized")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Error(err)
		return
	}
	if r.URL.Path == "/v1/operations/search" {
		s.search(w, body)
		return
	}
	signed, err := s.verifier.ParseRequest(body)
	if err != nil {
		problem(w, http.StatusBadRequest, "storage-proxy-request_create_invalid-input")
		return
	}
	req, err := s.verifier.Verify(body, storageproxy.FileID{OperationID: signed.OperationID, Attempt: signed.Attempt}, testNow())
	if err != nil {
		s.t.Errorf("the request %s does not verify: %v", signed.OperationID, err)
		problem(w, http.StatusBadRequest, "storage-proxy-request_create_invalid-input")
		return
	}
	if req.StorageProxyID != s.id {
		problem(w, http.StatusConflict, storageproxy.NewTargetMismatch().Code())
		return
	}
	name := storageproxy.FileName(req.OperationID, req.Attempt)
	if old, ok := s.files[name]; ok {
		if !bytes.Equal(old, body) {
			problem(w, http.StatusConflict, storageproxy.NewRequestConflict().Code())
			return
		}
	} else {
		s.files[name] = body
		s.requests = append(s.requests, req)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"operation_id": req.OperationID, "attempt": req.Attempt, "heartbeat": map[string]string{"updated_at": "2026-01-01T00:00:00Z"}})
}

func (s *storageProxyServer) search(w http.ResponseWriter, body []byte) {
	var in struct {
		OperationIDs []string `json:"operation_ids"`
	}
	if err := json.Unmarshal(body, &in); err != nil || len(in.OperationIDs) == 0 || len(in.OperationIDs) > 100 {
		problem(w, http.StatusBadRequest, "storage-proxy-operation_read_invalid-input")
		return
	}
	out := []json.RawMessage{}
	for _, id := range in.OperationIDs {
		if raw, ok := s.states[id]; ok {
			out = append(out, raw)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"operations": out, "heartbeat": map[string]string{"updated_at": "2026-01-01T00:00:00Z"}})
}

// setState writes the state of the latest attempt of an operation, signed with key.
func (s *storageProxyServer) setState(key storageproxy.Key, st storageproxy.OperationState) {
	s.t.Helper()
	signed, err := storageproxy.SignState(key, st)
	if err != nil {
		s.t.Fatal(err)
	}
	raw, err := signed.Encode()
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states[st.OperationID] = raw
}

func (s *storageProxyServer) state(op string, attempt int, state storageproxy.State) storageproxy.OperationState {
	return storageproxy.OperationState{OperationID: op, Attempt: attempt, StorageProxyID: s.id, Volume: testVolume, State: state}
}

func (s *storageProxyServer) setDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func (s *storageProxyServer) seen() []storageproxy.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

type proxyEnv struct {
	server *storageProxyServer
	keys   *staticKeys
	proxy  *vfoldermachine.Proxy
}

func newProxyEnv(t *testing.T) *proxyEnv {
	t.Helper()
	k1, k2 := mustKey(t, 1, 'a'), mustKey(t, 2, 'b')
	env := &proxyEnv{server: newStorageProxyServer(t, k1, k2), keys: &staticKeys{keys: []storageproxy.Key{k1, k2}}}
	env.proxy = env.newProxy(t)
	return env
}

// newProxy returns a Proxy with no memory of the operations, as after a restart.
func (e *proxyEnv) newProxy(t *testing.T) *vfoldermachine.Proxy {
	t.Helper()
	p, err := vfoldermachine.NewProxy([]vfoldermachine.ProxyConfig{{
		ID: e.server.id, Name: "sp", URL: e.server.srv.URL, Token: testToken, RequesterUID: 1000, Volumes: []string{testVolume},
	}}, e.keys, vfoldermachine.ProxyOptions{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func folder(id entity.VFolderID) vfolder.Folder {
	return vfolder.Folder{VolumeName: testVolume, QuotaScopeID: "user:" + uuid.Must(uuid.NewV7()).String(), VFolderID: id}
}

func createRequest(id entity.VFolderID) vfolder.FolderRequest {
	return vfolder.FolderRequest{
		OperationID: vfolder.OperationID(vfolder.OperationCreateFolder, id), Folder: folder(id), MaxQuotaScopeSize: 1 << 30, Mode: vfolder.DefaultFolderMode,
	}
}

func TestOperationNamesAreTheContractNames(t *testing.T) {
	id := newID()
	for op, want := range map[vfolder.Operation]storageproxy.Operation{
		vfolder.OperationCreateFolder: storageproxy.OperationCreateFolder,
		vfolder.OperationCloneFolder:  storageproxy.OperationCloneFolder,
		vfolder.OperationPurgeFolder:  storageproxy.OperationPurgeFolder,
	} {
		parts, err := storageproxy.ParseOperationID(vfolder.OperationID(op, id))
		if err != nil || parts.Operation != want || parts.VFolderID != id {
			t.Errorf("ParseOperationID(%s) = %+v, %v, want %s of %s", vfolder.OperationID(op, id), parts, err, want, id)
		}
	}
}

func TestProxyCreateFolderSignsTheRequestAndReportsTheState(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	req := createRequest(id)

	st, err := env.proxy.CreateFolder(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedRunning || st.ID != req.OperationID {
		t.Fatalf("CreateFolder = %+v, %v, want running", st, err)
	}
	seen := env.server.seen()
	if len(seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(seen))
	}
	got := seen[0]
	if got.Operation != storageproxy.OperationCreateFolder || got.Attempt != 1 || got.KeyVersion != 2 || got.StorageProxyID != env.server.id ||
		got.Volume != testVolume || got.VFolderID != id || got.QuotaScopeID != req.Folder.QuotaScopeID || got.Limit != 1<<30 || got.RequesterUID != 1000 {
		t.Errorf("request = %+v", got)
	}

	queries := []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}}
	if listed, err := env.proxy.ListOperations(t.Context(), queries); err != nil || len(listed) != 0 {
		t.Fatalf("before any state: %+v, %v, want none", listed, err)
	}
	env.server.setState(env.server.signer, env.server.state(req.OperationID, 1, storageproxy.StateRunning))
	if listed, err := env.proxy.ListOperations(t.Context(), queries); err != nil || len(listed) != 1 || listed[0].State != vfolder.ObservedRunning {
		t.Fatalf("running: %+v, %v", listed, err)
	}
	done := env.server.state(req.OperationID, 1, storageproxy.StateSucceeded)
	done.RelativePath = testPath
	env.server.setState(env.server.signer, done)
	listed, err := env.proxy.ListOperations(t.Context(), queries)
	if err != nil || len(listed) != 1 || listed[0].State != vfolder.ObservedSucceeded || listed[0].RelativePath != testPath || listed[0].ID != req.OperationID {
		t.Errorf("succeeded: %+v, %v, want the path %s", listed, err, testPath)
	}
}

func TestProxyReadsAFailedState(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	req := createRequest(id)
	if _, err := env.proxy.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	failed := env.server.state(req.OperationID, 1, storageproxy.StateFailed)
	failed.ErrorCode, failed.Message = "quota_exceeded", "no space"
	env.server.setState(env.server.signer, failed)
	listed, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}})
	if err != nil || len(listed) != 1 || listed[0].State != vfolder.ObservedFailed || listed[0].Code != "quota_exceeded" || listed[0].Message != "no space" {
		t.Errorf("ListOperations = %+v, %v", listed, err)
	}
}

func TestProxyRejectsAStateThatIsNotTheExpectedOne(t *testing.T) {
	other := mustKey(t, 2, 'x')
	for name, tc := range map[string]struct {
		mutate func(s *storageProxyServer, st *storageproxy.OperationState) storageproxy.Key
	}{
		"a bad signature": {func(s *storageProxyServer, _ *storageproxy.OperationState) storageproxy.Key { return other }},
		"another storage proxy": {func(s *storageProxyServer, st *storageproxy.OperationState) storageproxy.Key {
			st.StorageProxyID = uuid.Must(uuid.NewV7())
			return s.signer
		}},
		"another volume": {func(s *storageProxyServer, st *storageproxy.OperationState) storageproxy.Key {
			st.Volume = "vol2"
			return s.signer
		}},
		"another attempt": {func(s *storageProxyServer, st *storageproxy.OperationState) storageproxy.Key {
			st.Attempt = 2
			return s.signer
		}},
		"an unknown key version": {func(s *storageProxyServer, st *storageproxy.OperationState) storageproxy.Key {
			return mustKey(t, 9, 'z')
		}},
	} {
		t.Run(name, func(t *testing.T) {
			env := newProxyEnv(t)
			req := createRequest(newID())
			if _, err := env.proxy.CreateFolder(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			st := env.server.state(req.OperationID, 1, storageproxy.StateSucceeded)
			st.RelativePath = testPath
			key := tc.mutate(env.server, &st)
			env.server.setState(key, st)
			listed, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}})
			if err == nil || len(listed) != 0 {
				t.Errorf("ListOperations = %+v, %v, want an error and no status", listed, err)
			}
		})
	}
}

func TestProxyRejectsASucceededCreateWithoutAPath(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())
	if _, err := env.proxy.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	env.server.setState(env.server.signer, env.server.state(req.OperationID, 1, storageproxy.StateSucceeded))
	if listed, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}}); err == nil {
		t.Errorf("ListOperations = %+v, want an error", listed)
	}
}

func TestProxyTakesTheNextAttemptWhenOtherBytesExist(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())
	// The file of attempt 1 holds other bytes, as when the request was made with another expiry.
	env.server.files[storageproxy.FileName(req.OperationID, 1)] = []byte("other bytes")
	st, err := env.proxy.CreateFolder(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedRunning {
		t.Fatalf("CreateFolder = %+v, %v", st, err)
	}
	if seen := env.server.seen(); len(seen) != 1 || seen[0].Attempt != 2 {
		t.Errorf("requests = %+v, want one request of attempt 2", seen)
	}
}

func TestProxyGivesUpWhenEveryAttemptHoldsOtherBytes(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())
	for attempt := 1; attempt <= 8; attempt++ {
		env.server.files[storageproxy.FileName(req.OperationID, attempt)] = []byte("other bytes")
	}
	if st, err := env.proxy.CreateFolder(t.Context(), req); err == nil {
		t.Errorf("CreateFolder = %+v, want an error", st)
	}
}

func TestProxyRequestsAgainWithTheSameBytesInTheSameStep(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())
	for range 2 {
		if st, err := env.proxy.CreateFolder(t.Context(), req); err != nil || st.State != vfolder.ObservedRunning {
			t.Fatalf("CreateFolder = %+v, %v", st, err)
		}
	}
	if seen := env.server.seen(); len(seen) != 1 || seen[0].Attempt != 1 {
		t.Errorf("requests = %+v, want the one request of attempt 1", seen)
	}
}

func TestProxyRequestsTheNextAttemptAfterAFailedOne(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	w := folder(id)
	w.RelativePath = testPath
	req := vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationPurgeFolder, id), Folder: w}
	if _, err := env.proxy.PurgeFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	failed := env.server.state(req.OperationID, 1, storageproxy.StateFailed)
	failed.ErrorCode = "busy"
	env.server.setState(env.server.signer, failed)
	if listed, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}}); err != nil || len(listed) != 1 || listed[0].State != vfolder.ObservedFailed {
		t.Fatalf("ListOperations = %+v, %v", listed, err)
	}
	if _, err := env.proxy.PurgeFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	seen := env.server.seen()
	if len(seen) != 2 || seen[1].Attempt != 2 || seen[1].Operation != storageproxy.OperationPurgeFolder || seen[1].Path != testPath || seen[1].RequesterUID != 0 {
		t.Errorf("requests = %+v, want the purge again with attempt 2 and the path", seen)
	}
	// The state of attempt 1 is the latest until the Storage Proxy worker claims attempt 2: not reported.
	if listed, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: testVolume}}); err != nil || len(listed) != 0 {
		t.Errorf("ListOperations with the state of an older attempt = %+v, %v, want none", listed, err)
	}
}

func TestProxyAfterARestartAsksTheStorageProxyFirst(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())

	running := env.server.state(req.OperationID, 3, storageproxy.StateRunning)
	env.server.setState(env.server.signer, running)
	st, err := env.newProxy(t).CreateFolder(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedRunning {
		t.Fatalf("CreateFolder with a running state = %+v, %v", st, err)
	}
	if seen := env.server.seen(); len(seen) != 0 {
		t.Fatalf("requests = %+v, want none: the operation is running", seen)
	}

	failed := env.server.state(req.OperationID, 3, storageproxy.StateFailed)
	failed.ErrorCode = "busy"
	env.server.setState(env.server.signer, failed)
	if _, err := env.newProxy(t).CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if seen := env.server.seen(); len(seen) != 1 || seen[0].Attempt != 4 {
		t.Errorf("requests = %+v, want one request of attempt 4", seen)
	}

	done := env.server.state(req.OperationID, 4, storageproxy.StateSucceeded)
	done.RelativePath = testPath
	env.server.setState(env.server.signer, done)
	st, err = env.newProxy(t).CreateFolder(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedSucceeded || st.RelativePath != testPath {
		t.Errorf("CreateFolder with a succeeded state = %+v, %v", st, err)
	}
}

func TestProxyCloneFolder(t *testing.T) {
	env := newProxyEnv(t)
	id, src := newID(), newID()
	source := folder(src)
	source.RelativePath = "ef/gh/source"
	req := vfolder.CloneRequest{OperationID: vfolder.OperationID(vfolder.OperationCloneFolder, id), Source: source, Folder: folder(id), MaxQuotaScopeSize: 5}
	if st, err := env.proxy.CloneFolder(t.Context(), req); err != nil || st.State != vfolder.ObservedRunning {
		t.Fatalf("CloneFolder = %+v, %v", st, err)
	}
	if seen := env.server.seen(); len(seen) != 1 || seen[0].Operation != storageproxy.OperationCloneFolder || seen[0].CloneSource != "ef/gh/source" || seen[0].RequesterUID != 1000 {
		t.Errorf("requests = %+v", seen)
	}

	noPath := req
	noPath.Source.RelativePath = ""
	if st, err := env.proxy.CloneFolder(t.Context(), noPath); err != nil || st.State != vfolder.ObservedFailed || st.Code != vfoldermachine.CodeSourcePathMissing {
		t.Errorf("CloneFolder without a source path = %+v, %v, want failed", st, err)
	}
	across := req
	across.Source.VolumeName = "vol2"
	if st, err := env.proxy.CloneFolder(t.Context(), across); err != nil || st.State != vfolder.ObservedFailed || st.Code != vfoldermachine.CodeCloneAcrossVolume {
		t.Errorf("CloneFolder across volumes = %+v, %v, want failed", st, err)
	}
	if n := len(env.server.seen()); n != 1 {
		t.Errorf("requests = %d, want the one clone only", n)
	}
}

func TestProxyPurgeFolderWithoutAPathMakesNoRequest(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	st, err := env.proxy.PurgeFolder(t.Context(), vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationPurgeFolder, id), Folder: folder(id)})
	if err != nil || st.State != vfolder.ObservedSucceeded || len(env.server.seen()) != 0 {
		t.Errorf("PurgeFolder = %+v, %v, requests = %d", st, err, len(env.server.seen()))
	}
}

func TestProxyErrorsKeepTheToken(t *testing.T) {
	env := newProxyEnv(t)
	env.server.setDown(true)
	_, err := env.proxy.CreateFolder(t.Context(), createRequest(newID()))
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Errorf("CreateFolder error = %v, want an error without the token", err)
	}
	cfg := vfoldermachine.ProxyConfig{Token: testToken}
	if strings.Contains(cfg.String(), testToken) {
		t.Errorf("ProxyConfig.String() = %s, want the token hidden", cfg.String())
	}
}

func TestProxyAnUnservedVolumeIsAnError(t *testing.T) {
	env := newProxyEnv(t)
	req := createRequest(newID())
	req.Folder.VolumeName = "other"
	if _, err := env.proxy.CreateFolder(t.Context(), req); err == nil {
		t.Error("CreateFolder on a volume no Storage Proxy serves: want an error")
	}
	if _, err := env.proxy.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: "other"}}); err == nil {
		t.Error("ListOperations on a volume no Storage Proxy serves: want an error")
	}
}

func TestProxyReadsTheKeysAgainAfterTheRefreshTime(t *testing.T) {
	env := newProxyEnv(t)
	now := testNow()
	p, err := vfoldermachine.NewProxy([]vfoldermachine.ProxyConfig{{
		ID: env.server.id, Name: "sp", URL: env.server.srv.URL, Token: testToken, RequesterUID: 1000, Volumes: []string{testVolume},
	}}, env.keys, vfoldermachine.ProxyOptions{Now: func() time.Time { return now }, KeyRefresh: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := p.CreateFolder(t.Context(), createRequest(newID())); err != nil {
			t.Fatal(err)
		}
	}
	if env.keys.calls != 1 {
		t.Fatalf("key reads = %d, want 1 within the refresh time", env.keys.calls)
	}
	now = now.Add(2 * time.Minute)
	if _, err := p.CreateFolder(t.Context(), createRequest(newID())); err != nil {
		t.Fatal(err)
	}
	if env.keys.calls != 2 {
		t.Errorf("key reads = %d, want 2 after the refresh time", env.keys.calls)
	}
}

func TestNewProxyChecksTheConfig(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	good := vfoldermachine.ProxyConfig{ID: id, Name: "a", URL: "https://sp.example.com", Token: "t", RequesterUID: 1000, Volumes: []string{"v"}}
	keys := &staticKeys{}
	for name, tc := range map[string]struct {
		configs []vfoldermachine.ProxyConfig
		keys    vfoldermachine.KeySource
		opts    vfoldermachine.ProxyOptions
		ok      bool
	}{
		"good":                  {[]vfoldermachine.ProxyConfig{good}, keys, vfoldermachine.ProxyOptions{}, true},
		"no proxy":              {nil, keys, vfoldermachine.ProxyOptions{}, false},
		"no key source":         {[]vfoldermachine.ProxyConfig{good}, nil, vfoldermachine.ProxyOptions{}, false},
		"no id":                 {[]vfoldermachine.ProxyConfig{withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.ID = uuid.Nil })}, keys, vfoldermachine.ProxyOptions{}, false},
		"a relative url":        {[]vfoldermachine.ProxyConfig{withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.URL = "sp.example.com" })}, keys, vfoldermachine.ProxyOptions{}, false},
		"no token":              {[]vfoldermachine.ProxyConfig{withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.Token = "" })}, keys, vfoldermachine.ProxyOptions{}, false},
		"uid 0":                 {[]vfoldermachine.ProxyConfig{withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.RequesterUID = 0 })}, keys, vfoldermachine.ProxyOptions{}, false},
		"no volume":             {[]vfoldermachine.ProxyConfig{withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.Volumes = nil })}, keys, vfoldermachine.ProxyOptions{}, false},
		"a volume of two":       {[]vfoldermachine.ProxyConfig{good, withConfig(good, func(c *vfoldermachine.ProxyConfig) { c.Name = "b" })}, keys, vfoldermachine.ProxyOptions{}, false},
		"a ttl over the limit":  {[]vfoldermachine.ProxyConfig{good}, keys, vfoldermachine.ProxyOptions{RequestTTL: 2 * time.Hour}, false},
		"a ttl under the steps": {[]vfoldermachine.ProxyConfig{good}, keys, vfoldermachine.ProxyOptions{RequestTTL: 15 * time.Minute}, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := vfoldermachine.NewProxy(tc.configs, tc.keys, tc.opts)
			if (err == nil) != tc.ok {
				t.Errorf("NewProxy error = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}

func withConfig(c vfoldermachine.ProxyConfig, f func(*vfoldermachine.ProxyConfig)) vfoldermachine.ProxyConfig {
	f(&c)
	return c
}

func TestMuxSendsAVolumeToTheOneThatServesIt(t *testing.T) {
	env := newProxyEnv(t)
	fallback := vfoldermachine.NewFake()
	mux := vfoldermachine.Mux{Proxy: env.proxy, Fallback: fallback}

	served := createRequest(newID())
	other := createRequest(newID())
	other.Folder.VolumeName = "local"
	if st, err := mux.CreateFolder(t.Context(), served); err != nil || st.State != vfolder.ObservedRunning {
		t.Fatalf("CreateFolder on a served volume = %+v, %v", st, err)
	}
	if st, err := mux.CreateFolder(t.Context(), other); err != nil || st.State != vfolder.ObservedSucceeded {
		t.Fatalf("CreateFolder on another volume = %+v, %v, want the fake", st, err)
	}
	if n := len(env.server.seen()); n != 1 {
		t.Errorf("requests = %d, want the one of the served volume", n)
	}
	done := env.server.state(served.OperationID, 1, storageproxy.StateSucceeded)
	done.RelativePath = testPath
	env.server.setState(env.server.signer, done)
	listed, err := mux.ListOperations(t.Context(), []vfolder.OperationQuery{
		{ID: served.OperationID, Volume: testVolume}, {ID: other.OperationID, Volume: "local"},
	})
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListOperations = %+v, %v, want both", listed, err)
	}
}

func TestMachineCreateWaitsForTheStorageProxyAndRecordsThePath(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	w := vfolder.Work{ID: id, Folder: folder(id), MaxQuotaScopeSize: 100}
	s := &fakeStore{work: []vfolder.Work{w}}
	m, err := vfoldermachine.New(s, env.proxy)
	if err != nil {
		t.Fatal(err)
	}
	creating := rows(vfolder.StateCreating, lifecycle.NoRequest, id)

	// The Storage Proxy does not answer: the vfolder stays creating and the request is asked again.
	env.server.setDown(true)
	res, err := action(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating)
	if err != nil || !slices.Equal(kinds(res), []reconcile.ResultKind{reconcile.Retry}) {
		t.Fatalf("create while down: results = %v, %v, want retry", kinds(res), err)
	}
	if len(s.failures) != 1 || s.failures[0].Code != vfolder.CodeStorageUnavailable || s.observed != nil {
		t.Fatalf("failures = %+v, observed = %+v, want a failure row and no report", s.failures, s.observed)
	}

	// It returns: the request is made and reported running.
	env.server.setDown(false)
	res, err = action(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating)
	if err != nil || !slices.Equal(kinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed[id].State != vfolder.ObservedRunning {
		t.Fatalf("create after it returned: results = %v, observed = %+v, %v", kinds(res), s.observed, err)
	}

	// The report that it succeeded carries the path the Machine records.
	done := env.server.state(vfolder.OperationID(vfolder.OperationCreateFolder, id), 1, storageproxy.StateSucceeded)
	done.RelativePath = testPath
	env.server.setState(env.server.signer, done)
	res, err = action(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(kinds(res), []reconcile.ResultKind{reconcile.Applied}) {
		t.Fatalf("poll: results = %v, %v, want applied", kinds(res), err)
	}
	if st := s.observed[id]; st.State != vfolder.ObservedSucceeded || st.RelativePath != testPath || s.op != vfolder.OperationCreateFolder {
		t.Errorf("observed = %+v (%s), want succeeded with the path", st, s.op)
	}
}

func TestMachinePollFailsOnABadStateAndRecordsNothing(t *testing.T) {
	env := newProxyEnv(t)
	id := newID()
	s := &fakeStore{work: []vfolder.Work{{ID: id, Folder: folder(id)}}}
	m, err := vfoldermachine.New(s, env.proxy)
	if err != nil {
		t.Fatal(err)
	}
	creating := rows(vfolder.StateCreating, lifecycle.NoRequest, id)
	if _, err := action(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating); err != nil {
		t.Fatal(err)
	}
	s.observed = nil
	forged := env.server.state(vfolder.OperationID(vfolder.OperationCreateFolder, id), 1, storageproxy.StateSucceeded)
	forged.RelativePath = testPath
	env.server.setState(mustKey(t, 2, 'x'), forged)
	if _, err := action(t, m, "poll_create").Apply(t.Context(), creating); err == nil || s.observed != nil {
		t.Errorf("poll = %v, observed = %+v, want an error and no report", err, s.observed)
	}
}
