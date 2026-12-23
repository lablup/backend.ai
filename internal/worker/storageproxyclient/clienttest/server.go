// Package clienttest is a Storage Proxy api for the tests of the Storage Proxy client and of the
// Machine that uses it. It checks the component token and verifies every request with the worker
// keys as the Storage Proxy worker does, keeps the request files by name, and answers the states
// and the heartbeat the test sets. As the Storage Proxy worker does, it deletes a request file that
// has expired, judged by its clock, when no state claims it (SetState).
package clienttest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// Token is the component token the Server accepts.
const Token = "component-token"

// Volume is the volume the states of State are of.
const Volume = "vol1"

// Server is the Storage Proxy api. Build it with New.
type Server struct {
	// URL is the address of the api.
	URL string
	// ID is the storage proxy id of the Storage Proxy.
	ID uuid.UUID
	// Signer is the worker key that signs the states of State.
	Signer storageproxy.Key

	t        *testing.T
	verifier *storageproxy.Verifier

	mu       sync.Mutex
	down     bool
	dropNext bool
	reject   int
	now      func() time.Time
	beat     time.Time
	files    map[string][]byte
	expires  map[string]int64
	claimed  map[string]bool
	requests []storageproxy.Request
	states   map[string][]byte
	usage    []byte
}

// SetUsage sets the usage file of the Volume. Nil is no file.
func (s *Server) SetUsage(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usage = data
}

// New starts the Server with the worker keys. The key of the highest version, which is last, signs
// the states. The clock is fixed at 2027-01-15 08:00 UTC and the heartbeat follows the clock.
func New(t *testing.T, keys ...storageproxy.Key) *Server {
	t.Helper()
	v, err := storageproxy.NewVerifier(keys, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		ID: uuid.Must(uuid.NewV7()), Signer: keys[len(keys)-1], t: t, verifier: v,
		now:   func() time.Time { return time.Unix(1_800_000_000, 0) },
		files: map[string][]byte{}, states: map[string][]byte{}, expires: map[string]int64{}, claimed: map[string]bool{},
	}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	return s
}

// SetClock sets the clock the Server judges the expiry of a request by and answers the heartbeat
// with, when no heartbeat is set.
func (s *Server) SetClock(now func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// SetHeartbeat sets the time of the heartbeat of the Storage Proxy worker. The zero time makes the
// heartbeat follow the clock again.
func (s *Server) SetHeartbeat(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beat = at
}

// SetDown makes the Server answer 503 to every call.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// DropNextAnswer makes the Server keep the next request file and close the connection with no
// answer, as when the answer is lost.
func (s *Server) DropNextAnswer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropNext = true
}

// SetReject makes the Server answer the requests of operations with the status (400 or 404), as
// when it refuses them for good. Zero ends it.
func (s *Server) SetReject(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reject = status
}

// PutFile writes the request file of name with the bytes.
func (s *Server) PutFile(name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[name] = data
}

// HasFile reports whether the request file of name exists.
func (s *Server) HasFile(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[name]
	return ok
}

// File returns the bytes of the request file of name.
func (s *Server) File(name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.files[name])
}

// Seen returns the requests the Server took, in the order of the first time of each file.
func (s *Server) Seen() []storageproxy.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// State returns a state of the attempt of the operation on this Storage Proxy and Volume.
func (s *Server) State(operationID string, attempt int, state storageproxy.State) storageproxy.OperationState {
	return storageproxy.OperationState{OperationID: operationID, Attempt: attempt, StorageProxyID: s.ID, Volume: Volume, State: state}
}

// SetState writes the state of the latest attempt of an operation, signed with key.
func (s *Server) SetState(key storageproxy.Key, st storageproxy.OperationState) {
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
	s.claimed[storageproxy.FileName(st.OperationID, st.Attempt)] = true
}

// expire deletes the request files that have expired and that no state claims.
func (s *Server) expire() {
	now := s.now().Unix()
	for name, at := range s.expires {
		if at <= now && !s.claimed[name] {
			delete(s.files, name)
			delete(s.expires, name)
		}
	}
}

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Type      string `json:"type"`
		Title     string `json:"title"`
		ErrorCode string `json:"error_code"`
		Msg       string `json:"msg"`
	}{"about:blank", http.StatusText(status), code, "problem " + code})
}

func (s *Server) heartbeat() storageproxy.Heartbeat {
	if s.beat.IsZero() {
		return storageproxy.Heartbeat{UpdatedAt: s.now()}
	}
	return storageproxy.Heartbeat{UpdatedAt: s.beat}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	if s.down {
		problem(w, http.StatusServiceUnavailable, "storage-proxy-service_read_unavailable")
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		problem(w, http.StatusUnauthorized, "storage-proxy-token_read_unauthorized")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/v1/usage" {
		s.readUsage(w, r.URL.Query().Get("volume"))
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
	if s.reject != 0 {
		problem(w, s.reject, "storage-proxy-request_create_invalid-input")
		return
	}
	signed, err := s.verifier.ParseRequest(body)
	if err != nil {
		problem(w, http.StatusBadRequest, "storage-proxy-request_create_invalid-input")
		return
	}
	req, err := s.verifier.Verify(body, storageproxy.FileID{OperationID: signed.OperationID, Attempt: signed.Attempt}, s.now())
	if err != nil {
		s.t.Errorf("the request %s does not verify: %v", signed.OperationID, err)
		problem(w, http.StatusBadRequest, "storage-proxy-request_create_invalid-input")
		return
	}
	if req.StorageProxyID != s.ID {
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
		s.expires[name] = req.ExpiresAt
		s.requests = append(s.requests, req)
	}
	if s.dropNext {
		s.dropNext = false
		panic(http.ErrAbortHandler)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct {
		OperationID string                 `json:"operation_id"`
		Attempt     int                    `json:"attempt"`
		Heartbeat   storageproxy.Heartbeat `json:"heartbeat"`
	}{req.OperationID, req.Attempt, s.heartbeat()})
}

func (s *Server) readUsage(w http.ResponseWriter, volume string) {
	switch {
	case volume != Volume:
		problem(w, http.StatusNotFound, "storage-proxy-volume_read_not-found")
	case s.usage == nil:
		problem(w, http.StatusNotFound, "storage-proxy-usage_read_not-found")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(s.usage)
	}
}

func (s *Server) search(w http.ResponseWriter, body []byte) {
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
	_ = json.NewEncoder(w).Encode(struct {
		Operations []json.RawMessage      `json:"operations"`
		Heartbeat  storageproxy.Heartbeat `json:"heartbeat"`
	}{out, s.heartbeat()})
}
