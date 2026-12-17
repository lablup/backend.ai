package server_test

import (
	"bytes"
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
	"github.com/lablup/backend.ai/internal/storageproxy/server"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	token      = "component-token-0123456789"
	volumeName = "vol1"
)

func id(n byte) uuid.UUID {
	return uuid.UUID{0, 0, 0, 0, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, n}
}

type env struct {
	t    *testing.T
	root string
	h    http.Handler
	srv  *server.Handler
	key  storageproxy.Key
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	k, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h, err := server.New(server.Options{
		StorageProxyID: id(1),
		Volumes:        []volume.Location{{Name: volumeName, Root: root}},
		Token:          token,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, root: root, h: h.Routes(), srv: h, key: k, now: time.Now()}
}

func (e *env) call(method, path, auth string, body []byte) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *env) post(path string, v any) *httptest.ResponseRecorder {
	e.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.call(http.MethodPost, path, "Bearer "+token, b)
}

func (e *env) request(attempt int, edit func(*storageproxy.Request)) storageproxy.SignedRequest {
	e.t.Helper()
	r := storageproxy.Request{
		OperationID:    "create_folder:" + id(2).String(),
		Operation:      storageproxy.OperationCreateFolder,
		Attempt:        attempt,
		StorageProxyID: id(1),
		Volume:         volumeName,
		VFolderID:      entity.NewID[entity.VFolderKind](id(2)),
		QuotaScopeID:   "user:" + id(3).String(),
		RequesterUID:   1000,
		ExpiresAt:      e.now.Add(10 * time.Minute).Unix(),
	}
	if edit != nil {
		edit(&r)
	}
	s, err := storageproxy.Sign(e.key, r)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *env) requestFile(name string) []byte {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.root, ".bai", "requests", name))
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return p.ErrorCode
}

func TestCreateFolderWritesTheRequestFile(t *testing.T) {
	e := newEnv(t)
	s := e.request(1, nil)
	w := e.post("/v1/folders", s)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	name := storageproxy.FileName(s.OperationID, s.Attempt)
	want, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got := e.requestFile(name); !bytes.Equal(got, want) {
		t.Errorf("request file = %s, want %s", got, want)
	}
	var out struct {
		OperationID string `json:"operation_id"`
		Attempt     int    `json:"attempt"`
		Heartbeat   struct {
			UpdatedAt time.Time `json:"updated_at"`
		} `json:"heartbeat"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.OperationID != s.OperationID || out.Attempt != 1 || out.Heartbeat.UpdatedAt.Unix() != 0 {
		t.Errorf("response = %+v", out)
	}
	entries, err := os.ReadDir(filepath.Join(e.root, ".bai", "requests"))
	if err != nil || len(entries) != 1 {
		t.Errorf("requests directory = %v (%v), want only the request file", entries, err)
	}
}

func TestTheSameBytesAreAcceptedAgain(t *testing.T) {
	e := newEnv(t)
	s := e.request(1, nil)
	if w := e.post("/v1/folders", s); w.Code != http.StatusAccepted {
		t.Fatalf("first status = %d", w.Code)
	}
	name := storageproxy.FileName(s.OperationID, s.Attempt)
	path := filepath.Join(e.root, ".bai", "requests", name)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Even when the operation has a state file already.
	if err := os.WriteFile(filepath.Join(e.root, ".bai", "state", name), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := e.post("/v1/folders", s); w.Code != http.StatusAccepted {
		t.Fatalf("second status = %d, body %s", w.Code, w.Body)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Errorf("the request file was replaced: %v", err)
	}
}

func TestOtherBytesUnderTheSameNameAreAConflict(t *testing.T) {
	e := newEnv(t)
	first := e.request(1, nil)
	if w := e.post("/v1/folders", first); w.Code != http.StatusAccepted {
		t.Fatalf("first status = %d", w.Code)
	}
	other := e.request(1, func(r *storageproxy.Request) { r.Limit = 42 })
	w := e.post("/v1/folders", other)
	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if got, want := errorCode(t, w), storageproxy.NewRequestConflict().Code(); got != want {
		t.Errorf("error code = %q, want %q", got, want)
	}
	want, _ := first.Encode()
	if got := e.requestFile(storageproxy.FileName(first.OperationID, 1)); !bytes.Equal(got, want) {
		t.Errorf("the request file changed: %s", got)
	}
	// A new attempt is a new file.
	if w := e.post("/v1/folders", e.request(2, func(r *storageproxy.Request) { r.Limit = 42 })); w.Code != http.StatusAccepted {
		t.Errorf("attempt 2 status = %d, body %s", w.Code, w.Body)
	}
}

func TestAnotherStorageProxyAndAnotherVolume(t *testing.T) {
	e := newEnv(t)
	w := e.post("/v1/folders", e.request(1, func(r *storageproxy.Request) { r.StorageProxyID = id(8) }))
	if w.Code != http.StatusConflict || errorCode(t, w) != storageproxy.NewTargetMismatch().Code() {
		t.Errorf("another storage proxy: status %d, body %s", w.Code, w.Body)
	}
	w = e.post("/v1/folders", e.request(1, func(r *storageproxy.Request) { r.Volume = "other" }))
	if w.Code != http.StatusNotFound {
		t.Errorf("another volume: status %d, body %s", w.Code, w.Body)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.root, ".bai", "requests")); len(entries) != 0 {
		t.Errorf("a refused request left %d files", len(entries))
	}
}

func TestBadBodies(t *testing.T) {
	e := newEnv(t)
	good := e.request(1, nil)
	encode := func(edit func(m map[string]any)) []byte {
		b, _ := json.Marshal(good)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		edit(m)
		out, _ := json.Marshal(m)
		return out
	}
	cases := map[string][]byte{
		"not JSON":              []byte("{"),
		"empty":                 nil,
		"short hmac":            encode(func(m map[string]any) { m["hmac"] = "abcd" }),
		"upper case hmac":       encode(func(m map[string]any) { m["hmac"] = strings.Repeat("A", 64) }),
		"other operation":       encode(func(m map[string]any) { m["operation"] = "purge_folder" }),
		"operation id mismatch": encode(func(m map[string]any) { m["operation_id"] = "create_folder:" + id(5).String() }),
		"no requester uid":      encode(func(m map[string]any) { delete(m, "requester_uid") }),
		"attempt zero":          encode(func(m map[string]any) { m["attempt"] = 0 }),
	}
	for name, body := range cases {
		w := e.call(http.MethodPost, "/v1/folders", "Bearer "+token, body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, body %s", name, w.Code, w.Body)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(e.root, ".bai", "requests")); len(entries) != 0 {
		t.Errorf("a bad body left %d files", len(entries))
	}
}

func TestEveryOperationIsAccepted(t *testing.T) {
	e := newEnv(t)
	user := id(4)
	cases := []struct {
		path string
		op   storageproxy.Operation
		opID string
		edit func(r *storageproxy.Request)
	}{
		{"/v1/folders/clone", storageproxy.OperationCloneFolder, "clone_folder:" + id(2).String(), func(r *storageproxy.Request) { r.CloneSource = "a/b" }},
		{"/v1/folders/purge", storageproxy.OperationPurgeFolder, "purge_folder:" + id(2).String(), func(r *storageproxy.Request) {
			r.Path, r.QuotaScopeID, r.RequesterUID = "p/q", "", 0
		}},
		{"/v1/user-directories", storageproxy.OperationCreateUserDirectory, "create_user_directory:" + id(2).String() + ":" + user.String(), func(r *storageproxy.Request) {
			r.Path = "p/q.users/" + user.String()
		}},
		{"/v1/usage/refresh", storageproxy.OperationRefreshUsage, "refresh_usage:" + volumeName + ":2027-01-15T08:00:00Z", func(r *storageproxy.Request) {
			r.VFolderID, r.QuotaScopeID, r.RequesterUID = entity.VFolderID{}, "", 0
		}},
	}
	for _, c := range cases {
		s := e.request(1, func(r *storageproxy.Request) {
			r.Operation, r.OperationID = c.op, c.opID
			c.edit(r)
		})
		if w := e.post(c.path, s); w.Code != http.StatusAccepted {
			t.Errorf("%s: status = %d, body %s", c.op, w.Code, w.Body)
		}
	}
}

func TestComponentToken(t *testing.T) {
	e := newEnv(t)
	body, _ := json.Marshal(e.request(1, nil))
	for name, auth := range map[string]string{
		"none":       "",
		"wrong":      "Bearer component-token-0123456780",
		"other kind": "Basic " + token,
		"bare":       token,
	} {
		if w := e.call(http.MethodPost, "/v1/folders", auth, body); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, w.Code)
		}
	}
	if w := e.call(http.MethodGet, "/v1/heartbeat", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("heartbeat without a token: status = %d, want 401", w.Code)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.root, ".bai", "requests")); len(entries) != 0 {
		t.Errorf("an unauthenticated request left %d files", len(entries))
	}
}

func writeState(t *testing.T, e *env, s storageproxy.OperationState) storageproxy.SignedState {
	t.Helper()
	signed, err := storageproxy.SignState(e.key, s)
	if err != nil {
		t.Fatal(err)
	}
	data, err := signed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	name := storageproxy.FileName(s.OperationID, s.Attempt)
	if err := os.WriteFile(filepath.Join(e.root, ".bai", "state", name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestListOperationsPassesTheLatestStateThrough(t *testing.T) {
	e := newEnv(t)
	op := "create_folder:" + id(2).String()
	base := storageproxy.OperationState{OperationID: op, StorageProxyID: id(1), Volume: volumeName}
	first := base
	first.Attempt, first.State, first.ErrorCode, first.Message = 1, storageproxy.StateFailed, "internal", "boom"
	second := base
	second.Attempt, second.State, second.RelativePath = 2, storageproxy.StateSucceeded, "user/"+id(3).String()+"/"+id(2).String()
	writeState(t, e, first)
	signed := writeState(t, e, second)
	hb := time.Unix(1_800_000_000, 0).UTC()
	data, _ := json.Marshal(storageproxy.Heartbeat{UpdatedAt: hb})
	if err := os.WriteFile(filepath.Join(e.root, ".bai", "heartbeat"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	e.srv.RefreshHeartbeat(volumeName)
	unknown := "purge_folder:" + id(6).String()
	w := e.post("/v1/operations/search", map[string]any{"operation_ids": []string{op, unknown}})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var out struct {
		Operations []struct {
			OperationID  string `json:"operation_id"`
			Attempt      int    `json:"attempt"`
			State        string `json:"state"`
			RelativePath string `json:"relative_path"`
			Hmac         string `json:"hmac"`
			KeyVersion   int    `json:"key_version"`
		} `json:"operations"`
		Heartbeat struct {
			UpdatedAt time.Time `json:"updated_at"`
		} `json:"heartbeat"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Operations) != 1 {
		t.Fatalf("operations = %+v, want only the known one", out.Operations)
	}
	got := out.Operations[0]
	if got.Attempt != 2 || got.State != "succeeded" || got.RelativePath != second.RelativePath || got.Hmac != signed.HMAC || got.KeyVersion != 1 {
		t.Errorf("operation = %+v", got)
	}
	if !out.Heartbeat.UpdatedAt.Equal(hb) {
		t.Errorf("heartbeat = %v, want %v", out.Heartbeat.UpdatedAt, hb)
	}
	// A bad operation id is a bad request.
	if w := e.post("/v1/operations/search", map[string]any{"operation_ids": []string{"nope"}}); w.Code != http.StatusBadRequest {
		t.Errorf("bad id: status = %d, body %s", w.Code, w.Body)
	}
	// The heartbeat query.
	hw := e.call(http.MethodGet, "/v1/heartbeat", "Bearer "+token, nil)
	if hw.Code != http.StatusOK || !strings.Contains(hw.Body.String(), "2027-01-15T08:00:00Z") {
		t.Errorf("heartbeat: status = %d, body %s", hw.Code, hw.Body)
	}
}

func TestMissingManagementDirectoryIsAnInternalError(t *testing.T) {
	e := newEnv(t)
	if err := os.RemoveAll(filepath.Join(e.root, ".bai")); err != nil {
		t.Fatal(err)
	}
	if w := e.post("/v1/folders", e.request(1, nil)); w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, body %s, want 500", w.Code, w.Body)
	}
	if w := e.post("/v1/operations/search", map[string]any{"operation_ids": []string{"create_folder:" + id(2).String()}}); w.Code != http.StatusInternalServerError {
		t.Errorf("search status = %d, body %s, want 500", w.Code, w.Body)
	}
}

func TestBodyOverTheLimitIsRefused(t *testing.T) {
	e := newEnv(t)
	valid, err := json.Marshal(e.request(1, nil))
	if err != nil {
		t.Fatal(err)
	}
	const limit = 64 << 10
	fits := append(bytes.Repeat([]byte(" "), limit-len(valid)), valid...)
	if w := e.call(http.MethodPost, "/v1/folders", "Bearer "+token, fits); w.Code != http.StatusAccepted {
		t.Fatalf("a valid request of the limit: status = %d, body %s, want 202", w.Code, w.Body)
	}
	over := append(bytes.Repeat([]byte(" "), limit+2-len(valid)), valid...)
	if w := e.call(http.MethodPost, "/v1/folders", "Bearer "+token, over); w.Code != http.StatusBadRequest {
		t.Errorf("a valid request over the limit: status = %d, body %s, want 400", w.Code, w.Body)
	}
}

func TestListOperationsHasItsOwnBodyLimit(t *testing.T) {
	e := newEnv(t)
	body, err := json.Marshal(map[string]any{"operation_ids": []string{"create_folder:" + id(2).String()}})
	if err != nil {
		t.Fatal(err)
	}
	padded := append(bytes.Repeat([]byte(" "), 100<<10), body...)
	if w := e.call(http.MethodPost, "/v1/operations/search", "Bearer "+token, padded); w.Code != http.StatusOK {
		t.Errorf("a list body over the file limit: status = %d, body %s, want 200", w.Code, w.Body)
	}
	padded = append(bytes.Repeat([]byte(" "), 2<<20), body...)
	if w := e.call(http.MethodPost, "/v1/operations/search", "Bearer "+token, padded); w.Code != http.StatusBadRequest {
		t.Errorf("a list body over its limit: status = %d, body %s, want 400", w.Code, w.Body)
	}
}

func TestAStateFileWithTheSameModTimeIsFoundAfterTheMaxAge(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	k, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	h, err := server.New(server.Options{
		StorageProxyID: id(1), Token: token, Volumes: []volume.Location{{Name: volumeName, Root: root}},
		IndexSettle: time.Second, IndexMaxAge: time.Minute, Now: func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, root: root, h: h.Routes(), srv: h, key: k}
	stateDir := filepath.Join(root, ".bai", "state")
	pinned := time.Now().Add(-time.Hour)
	pin := func() {
		if err := os.Chtimes(stateDir, pinned, pinned); err != nil {
			t.Fatal(err)
		}
	}
	pin()
	op := "create_folder:" + id(2).String()
	list := func() string {
		w := e.post("/v1/operations/search", map[string]any{"operation_ids": []string{op}})
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	list()
	clock = clock.Add(5 * time.Second)
	list()
	writeState(t, e, storageproxy.OperationState{OperationID: op, Attempt: 1, StorageProxyID: id(1), Volume: volumeName, State: storageproxy.StateSucceeded, RelativePath: "user/x/y"})
	pin()
	clock = clock.Add(5 * time.Second)
	if got := list(); strings.Contains(got, `"state":"succeeded"`) {
		t.Fatalf("the listing was made again inside the max age: %s", got)
	}
	clock = clock.Add(2 * time.Minute)
	if got := list(); !strings.Contains(got, `"state":"succeeded"`) {
		t.Errorf("the state file is not found after the max age: %s", got)
	}
}

func TestHeartbeatOfTheAnsweredVolumesOnly(t *testing.T) {
	stale, fresh := t.TempDir(), t.TempDir()
	for _, r := range []string{stale, fresh} {
		if err := volume.InitManagement(r, -1); err != nil {
			t.Fatal(err)
		}
	}
	k, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h, err := server.New(server.Options{
		StorageProxyID: id(1), Token: token,
		Volumes: []volume.Location{{Name: "stale", Root: stale}, {Name: "fresh", Root: fresh}},
	})
	if err != nil {
		t.Fatal(err)
	}
	beat := func(root string, t0 time.Time) {
		data, _ := json.Marshal(storageproxy.Heartbeat{UpdatedAt: t0})
		if err := os.WriteFile(filepath.Join(root, ".bai", "heartbeat"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, recent := time.Unix(1_700_000_000, 0).UTC(), time.Unix(1_800_000_000, 0).UTC()
	beat(stale, old)
	beat(fresh, recent)
	h.RefreshHeartbeat("stale")
	h.RefreshHeartbeat("fresh")
	op := "create_folder:" + id(2).String()
	st := storageproxy.OperationState{OperationID: op, Attempt: 1, StorageProxyID: id(1), Volume: "fresh", State: storageproxy.StateSucceeded, RelativePath: "user/x/y"}
	signed, _ := storageproxy.SignState(k, st)
	data, _ := signed.Encode()
	if err := os.WriteFile(filepath.Join(fresh, ".bai", "state", storageproxy.FileName(op, 1)), data, 0o644); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, h: h.Routes()}
	w := e.post("/v1/operations/search", map[string]any{"operation_ids": []string{op}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"updated_at":"2027-01-15T08:00:00Z"`) {
		t.Errorf("state in the fresh volume: status %d, body %s, want the fresh heartbeat", w.Code, w.Body)
	}
	w = e.call(http.MethodGet, "/v1/heartbeat", "Bearer "+token, nil)
	if !strings.Contains(w.Body.String(), "2023-11-14") {
		t.Errorf("heartbeat query = %s, want the oldest volume", w.Body)
	}
}
