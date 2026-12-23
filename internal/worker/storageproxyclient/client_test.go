package storageproxyclient_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient/clienttest"
)

const (
	testPath         = "ab/cd/folder"
	defaultRetryBase = 30 * time.Second
)

func newID() entity.VFolderID { return entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7())) }

func mustKey(t *testing.T, version int, fill byte) storageproxy.Key {
	t.Helper()
	k, err := storageproxy.NewKey(version, bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type staticKeys struct {
	mu    sync.Mutex
	keys  []storageproxy.Key
	calls int
	fail  bool
}

func (s *staticKeys) WorkerKeys(context.Context, uuid.UUID) ([]storageproxy.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.fail {
		return nil, errors.New("the database is down")
	}
	return s.keys, nil
}

// clock is the time of a test. The Storage Proxy server and the Client read the same one.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func (c *clock) advance(d time.Duration) { c.now = c.now.Add(d) }

type env struct {
	t      *testing.T
	server *clienttest.Server
	keys   *staticKeys
	clock  *clock
	// attempts is the attempt state in the database: every Client of the test shares it.
	attempts *storageproxyclient.MemoryAttempts
	client   *storageproxyclient.Client
}

func newEnv(t *testing.T) *env {
	t.Helper()
	k1, k2 := mustKey(t, 1, 'a'), mustKey(t, 2, 'b')
	e := &env{t: t, server: clienttest.New(t, k1, k2), keys: &staticKeys{keys: []storageproxy.Key{k1, k2}}, clock: &clock{now: time.Unix(1_800_000_000, 0)}, attempts: &storageproxyclient.MemoryAttempts{}}
	e.server.SetClock(e.clock.Now)
	e.client = e.newClient()
	return e
}

// newClient returns a new Client on the attempt state of the test, as after a restart.
func (e *env) newClient() *storageproxyclient.Client {
	e.t.Helper()
	return e.newClientWith(storageproxyclient.Options{})
}

// newClientWith is newClient with the options, whose clock and attempt state are the test's.
func (e *env) newClientWith(opts storageproxyclient.Options) *storageproxyclient.Client {
	e.t.Helper()
	if opts.Now == nil {
		opts.Now = e.clock.Now
	}
	opts.Attempts = e.attempts
	c, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, e.keys, opts)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func folder(id entity.VFolderID) vfolder.Folder {
	return vfolder.Folder{VolumeName: clienttest.Volume, QuotaScopeID: "user:" + uuid.Must(uuid.NewV7()).String(), VFolderID: id}
}

func createRequest(id entity.VFolderID) vfolder.FolderRequest {
	return vfolder.FolderRequest{
		OperationID: vfolder.OperationID(vfolder.OperationCreateFolder, id), Folder: folder(id), MaxQuotaScopeSize: 1 << 30, Mode: vfolder.DefaultFolderMode,
	}
}

func purgeRequest(id entity.VFolderID) vfolder.FolderRequest {
	f := folder(id)
	f.RelativePath = testPath
	return vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationPurgeFolder, id), Folder: f}
}

func query(op string) []vfolder.OperationQuery {
	return []vfolder.OperationQuery{{ID: op, Volume: clienttest.Volume}}
}

func (e *env) list(c *storageproxyclient.Client, op string) []vfolder.Listing {
	e.t.Helper()
	got, err := c.ListOperations(e.t.Context(), query(op))
	if err != nil {
		e.t.Fatalf("ListOperations: %v", err)
	}
	return got
}

func (e *env) succeed(op string, attempt int) {
	st := e.server.State(op, attempt, storageproxy.StateSucceeded)
	st.RelativePath = testPath
	e.server.SetState(e.server.Signer, st)
}

func (e *env) fail(op string, attempt int, code string) {
	st := e.server.State(op, attempt, storageproxy.StateFailed)
	st.ErrorCode, st.Message = code, "it failed: "+code
	e.server.SetState(e.server.Signer, st)
}

func wantRunning(t *testing.T, st vfolder.Status, err error) {
	t.Helper()
	if err != nil || st.State != vfolder.ObservedRunning {
		t.Fatalf("status = %+v, %v, want running", st, err)
	}
}

func TestOperationNamesAreTheContractNames(t *testing.T) {
	id := newID()
	for op, want := range map[vfolder.Operation]storageproxy.Operation{
		vfolder.OperationCreateFolder: storageproxy.OperationCreateFolder,
		vfolder.OperationCloneFolder:  storageproxy.OperationCloneFolder,
		vfolder.OperationPurgeFolder:  storageproxy.OperationPurgeFolder,
		// A user directory has the ids of the vfolder and the user: see UserDirectoryOperationID.
		vfolder.OperationCreateUserDirectory: storageproxy.OperationCreateUserDirectory,
	} {
		opID := vfolder.OperationID(op, id)
		if op == vfolder.OperationCreateUserDirectory {
			opID = vfolder.UserDirectoryOperationID(id, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
		}
		parts, err := storageproxy.ParseOperationID(opID)
		if err != nil || parts.Operation != want || parts.VFolderID != id {
			t.Errorf("ParseOperationID(%s) = %+v, %v, want %s of %s", opID, parts, err, want, id)
		}
	}
}

func TestCreateFolderSignsTheRequestAndReportsTheState(t *testing.T) {
	e := newEnv(t)
	id := newID()
	req := createRequest(id)

	st, err := e.client.CreateFolder(t.Context(), req)
	wantRunning(t, st, err)
	if st.ID != req.OperationID {
		t.Errorf("status id = %s, want %s", st.ID, req.OperationID)
	}
	seen := e.server.Seen()
	if len(seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(seen))
	}
	got := seen[0]
	if got.Operation != storageproxy.OperationCreateFolder || got.Attempt != 1 || got.KeyVersion != 2 || got.StorageProxyID != e.server.ID ||
		got.Volume != clienttest.Volume || got.VFolderID != id || got.QuotaScopeID != req.Folder.QuotaScopeID || got.Limit != 1<<30 || got.RequesterUID != 1000 {
		t.Errorf("request = %+v", got)
	}

	if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
		t.Fatalf("before any state: %+v, want none", listed)
	}
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 1, storageproxy.StateRunning))
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Err != nil || listed[0].Resend || listed[0].Status.State != vfolder.ObservedRunning {
		t.Fatalf("running: %+v", listed)
	}
	e.succeed(req.OperationID, 1)
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || listed[0].Err != nil || listed[0].Status.State != vfolder.ObservedSucceeded || listed[0].Status.RelativePath != testPath || listed[0].ID != req.OperationID {
		t.Errorf("succeeded: %+v, want the path %s", listed, testPath)
	}
}

func TestAFinalFailedStateIsReported(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	_, err := e.client.CreateFolder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	e.fail(req.OperationID, 1, "quota_exceeded")
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || listed[0].Resend || listed[0].Err != nil || listed[0].Status.State != vfolder.ObservedFailed || listed[0].Status.Code != "quota_exceeded" {
		t.Errorf("ListOperations = %+v, want a final failed status", listed)
	}
}

func TestAStateThatIsNotTheExpectedOneIsAnErrorOfItsOperation(t *testing.T) {
	other := mustKey(t, 2, 'x')
	for name, mutate := range map[string]func(s *clienttest.Server, st *storageproxy.OperationState) storageproxy.Key{
		"a bad signature": func(_ *clienttest.Server, _ *storageproxy.OperationState) storageproxy.Key { return other },
		"another storage proxy": func(s *clienttest.Server, st *storageproxy.OperationState) storageproxy.Key {
			st.StorageProxyID = uuid.Must(uuid.NewV7())
			return s.Signer
		},
		"another volume": func(s *clienttest.Server, st *storageproxy.OperationState) storageproxy.Key {
			st.Volume = "vol2"
			return s.Signer
		},
		"an unknown key version": func(*clienttest.Server, *storageproxy.OperationState) storageproxy.Key { return mustKey(t, 9, 'z') },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			req := createRequest(newID())
			if _, err := e.client.CreateFolder(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			st := e.server.State(req.OperationID, 1, storageproxy.StateSucceeded)
			st.RelativePath = testPath
			key := mutate(e.server, &st)
			e.server.SetState(key, st)
			listed := e.list(e.client, req.OperationID)
			if len(listed) != 1 || listed[0].Err == nil || listed[0].Resend || listed[0].Status.State != "" {
				t.Errorf("ListOperations = %+v, want the error of the operation and no status", listed)
			}
		})
	}
}

func TestABadStateFailsOnlyItsOwnOperation(t *testing.T) {
	e := newEnv(t)
	good, bad := createRequest(newID()), createRequest(newID())
	for _, r := range []vfolder.FolderRequest{good, bad} {
		if _, err := e.client.CreateFolder(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	e.succeed(good.OperationID, 1)
	forged := e.server.State(bad.OperationID, 1, storageproxy.StateSucceeded)
	forged.RelativePath = testPath
	e.server.SetState(mustKey(t, 2, 'x'), forged)

	listed, err := e.client.ListOperations(t.Context(), []vfolder.OperationQuery{
		{ID: good.OperationID, Volume: clienttest.Volume}, {ID: bad.OperationID, Volume: clienttest.Volume}, {ID: good.OperationID + "x", Volume: "other"},
	})
	if err != nil || len(listed) != 3 {
		t.Fatalf("ListOperations = %+v, %v, want three listings", listed, err)
	}
	by := map[string]vfolder.Listing{}
	for _, l := range listed {
		by[l.ID] = l
	}
	if l := by[good.OperationID]; l.Err != nil || l.Status.State != vfolder.ObservedSucceeded {
		t.Errorf("the good operation = %+v, want succeeded", l)
	}
	if l := by[bad.OperationID]; l.Err == nil || l.Status.State != "" {
		t.Errorf("the forged operation = %+v, want an error and no status", l)
	}
	if l := by[good.OperationID+"x"]; l.Err == nil {
		t.Errorf("an unserved volume = %+v, want an error", l)
	}
}

func TestASucceededCreateWithoutAPathFailsTheOperation(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	if _, err := e.client.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 1, storageproxy.StateSucceeded))
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || listed[0].Err != nil || listed[0].Resend || listed[0].Status.State != vfolder.ObservedFailed || listed[0].Status.Code != vfolder.CodePathMissing {
		t.Errorf("ListOperations = %+v, want the operation failed with %s, not an error to retry", listed, vfolder.CodePathMissing)
	}
}
func TestAStateOfANewerAttemptIsAdoptedAndOlderOnesAreSkipped(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	if _, err := e.client.CreateFolder(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	// The Storage Proxy holds attempt 3, requested before this Client lost its memory of it.
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 3, storageproxy.StateRunning))
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Err != nil || listed[0].Status.State != vfolder.ObservedRunning {
		t.Fatalf("a state of attempt 3 = %+v, want it reported", listed)
	}
	// Attempt 3 is now the one asked about: the state of attempt 2 is the one of an older attempt.
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 2, storageproxy.StateRunning))
	if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
		t.Errorf("a state of attempt 2 after attempt 3 = %+v, want none", listed)
	}
}

func TestAConflictOnTheFileNameMeansTheRequestExists(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	// The file of attempt 1 holds other bytes, as when the request was made with another expiry.
	e.server.PutFile(storageproxy.FileName(req.OperationID, 1), []byte("other bytes"))
	st, err := e.client.CreateFolder(t.Context(), req)
	wantRunning(t, st, err)
	if seen := e.server.Seen(); len(seen) != 0 {
		t.Errorf("requests = %+v, want none: the attempt does not advance on a conflict", seen)
	}
	if e.server.HasFile(storageproxy.FileName(req.OperationID, 2)) {
		t.Error("attempt 2 exists: a conflict must not request the next attempt")
	}
	// It is asked again with no new request while the attempt runs.
	wantRunning(t, mustCreate(t, e.client, req), nil)
	if seen := e.server.Seen(); len(seen) != 0 {
		t.Errorf("requests = %+v, want none", seen)
	}
}

func mustCreate(t *testing.T, c *storageproxyclient.Client, req vfolder.FolderRequest) vfolder.Status {
	t.Helper()
	st, err := c.CreateFolder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestALostAnswerIsFollowedByTheSameBytesInALaterStep(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	name := storageproxy.FileName(req.OperationID, 1)

	e.server.DropNextAnswer()
	if st, err := e.client.CreateFolder(t.Context(), req); err == nil {
		t.Fatalf("CreateFolder = %+v, want the error of the lost answer", st)
	}
	first := e.server.File(name)
	if len(first) == 0 {
		t.Fatal("the Storage Proxy kept no request file")
	}

	// The request is made again in a later expiry step, before the request expires.
	e.clock.advance(15 * time.Minute)
	wantRunning(t, mustCreate(t, e.client, req), nil)
	if got := e.server.File(name); !bytes.Equal(got, first) {
		t.Errorf("the request file changed: the request is made again with other bytes")
	}
	if seen := e.server.Seen(); len(seen) != 1 || seen[0].Attempt != 1 {
		t.Errorf("requests = %+v, want the one request of attempt 1", seen)
	}
	if e.server.HasFile(storageproxy.FileName(req.OperationID, 2)) {
		t.Error("attempt 2 exists while attempt 1 is not known to have failed")
	}
}

func TestARestartBetweenTheAnswerAndTheStateResumesTheSavedAttempt(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	first := e.server.File(storageproxy.FileName(req.OperationID, 1))

	restarted := e.newClient()
	e.clock.advance(15 * time.Minute)
	// The saved attempt is confirmed and its request has not expired: nothing is asked again.
	if listed := e.list(restarted, req.OperationID); len(listed) != 0 {
		t.Fatalf("ListOperations after a restart = %+v, want none", listed)
	}
	// A request of the operation sends the same bytes, with the expiry saved.
	wantRunning(t, mustCreate(t, restarted, req), nil)
	if got := e.server.File(storageproxy.FileName(req.OperationID, 1)); !bytes.Equal(got, first) {
		t.Error("the request file changed after a restart")
	}
	if e.server.HasFile(storageproxy.FileName(req.OperationID, 2)) {
		t.Error("attempt 2 exists after a restart: the next attempt was requested while attempt 1 runs")
	}
	if seen := e.server.Seen(); len(seen) != 1 {
		t.Errorf("requests = %+v, want the one request of attempt 1", seen)
	}
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 1, storageproxy.StateRunning))
	if listed := e.list(restarted, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedRunning {
		t.Errorf("running = %+v", listed)
	}
	e.succeed(req.OperationID, 1)
	if listed := e.list(restarted, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedSucceeded {
		t.Errorf("succeeded = %+v", listed)
	}
}
func TestATransientFailureIsFollowedByTheNextAttemptAfterTheBackoff(t *testing.T) {
	for _, code := range []string{"unknown_key_version", "interrupted", "superseded", "expired"} {
		t.Run(code, func(t *testing.T) {
			e := newEnv(t)
			req := createRequest(newID())
			wantRunning(t, mustCreate(t, e.client, req), nil)
			e.fail(req.OperationID, 1, code)
			// Within the backoff the failed attempt is waited out: no resend, no new attempt.
			if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
				t.Fatalf("ListOperations within the backoff = %+v, want none", listed)
			}
			wantRunning(t, mustCreate(t, e.client, req), nil)
			if seen := e.server.Seen(); len(seen) != 1 {
				t.Fatalf("requests = %+v, want no new attempt within the backoff", seen)
			}
			e.clock.advance(defaultRetryBase)
			if listed := e.list(e.client, req.OperationID); len(listed) != 1 || !listed[0].Resend || listed[0].Status.Code != code || listed[0].Status.Message != "it failed: "+code {
				t.Fatalf("ListOperations after the backoff = %+v, want a resend with the failed state", listed)
			}
			wantRunning(t, mustCreate(t, e.client, req), nil)
			if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
				t.Fatalf("requests = %+v, want attempt 2 after the failure", seen)
			}
			// The state of attempt 1 is the latest until the Storage Proxy worker claims attempt 2.
			if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
				t.Errorf("ListOperations with the state of an older attempt = %+v, want none", listed)
			}
			e.succeed(req.OperationID, 2)
			if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedSucceeded {
				t.Errorf("succeeded = %+v", listed)
			}
		})
	}
}
func TestAFinalFailureIsReportedOnceAndTheRequestAfterItTakesTheNextAttempt(t *testing.T) {
	e := newEnv(t)
	req := purgeRequest(newID())
	wantRunning(t, mustCreate2(t, e.client, req), nil)
	e.fail(req.OperationID, 1, "busy")
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Resend || listed[0].Status.State != vfolder.ObservedFailed {
		t.Fatalf("ListOperations = %+v, want a final failure", listed)
	}
	if seen := e.server.Seen(); len(seen) != 1 {
		t.Fatalf("requests = %+v, want none after the first", seen)
	}
	// The requester asks again after its backoff, also after a restart: the next attempt is requested.
	wantRunning(t, mustCreate2(t, e.newClient(), req), nil)
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 || seen[1].Operation != storageproxy.OperationPurgeFolder || seen[1].Path != testPath || seen[1].RequesterUID != 0 {
		t.Errorf("requests = %+v, want the purge again with attempt 2 and the path", seen)
	}
}

func TestAFinalFailureOfAnExpiredAttemptIsReturnedAsItIs(t *testing.T) {
	e := newEnv(t)
	req := purgeRequest(newID())
	wantRunning(t, mustCreate2(t, e.client, req), nil)
	e.fail(req.OperationID, 1, "busy")
	e.clock.advance(time.Hour)
	st, err := e.newClient().PurgeFolder(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedFailed || st.Code != "busy" {
		t.Fatalf("PurgeFolder with a failed state = %+v, %v, want it returned as it is", st, err)
	}
	if seen := e.server.Seen(); len(seen) != 1 {
		t.Fatalf("requests = %+v, want none after the first", seen)
	}
	wantRunning(t, mustCreate2(t, e.newClient(), req), nil)
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
		t.Errorf("requests = %+v, want attempt 2 after the answer", seen)
	}
}
func mustCreate2(t *testing.T, c *storageproxyclient.Client, req vfolder.FolderRequest) vfolder.Status {
	t.Helper()
	st, err := c.PurgeFolder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestAnOperationWithNoSavedAttemptBeginsWithTheFirstAttempt(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	// The attempt state is saved before the first request, so none means no request was made.
	wantRunning(t, mustCreate(t, e.newClient(), req), nil)
	if seen := e.server.Seen(); len(seen) != 1 || seen[0].Attempt != 1 {
		t.Fatalf("requests = %+v, want one request of attempt 1", seen)
	}
	saved, err := e.attempts.Attempts(t.Context(), []string{req.OperationID})
	if err != nil || saved[req.OperationID].Number != 1 || saved[req.OperationID].Unconfirmed {
		t.Errorf("saved = %+v, %v, want attempt 1, confirmed", saved, err)
	}
}
func TestARequestThatNothingClaimedIsRequestedAgainOnceTheWorkerIsBack(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	requested := e.clock.now
	// The Storage Proxy worker stops: its heartbeat stays where it was.
	e.server.SetHeartbeat(requested)

	// The request is not expired: wait.
	e.clock.advance(20 * time.Minute)
	if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
		t.Fatalf("before the expiry = %+v, want none", listed)
	}
	// The request has expired and the worker is still down: the request is not asked again yet.
	e.clock.advance(time.Hour)
	if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
		t.Fatalf("expired with the worker down = %+v, want none", listed)
	}
	wantRunning(t, mustCreate(t, e.client, req), nil)
	if seen := e.server.Seen(); len(seen) != 1 {
		t.Fatalf("requests = %+v, want no request while the worker is down", seen)
	}

	// The worker returns without having run the expired request.
	e.server.SetHeartbeat(time.Time{})
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("expired with the worker back = %+v, want a resend", listed)
	}
	wantRunning(t, mustCreate(t, e.client, req), nil)
	seen := e.server.Seen()
	if len(seen) != 2 || seen[1].Attempt != 2 || seen[1].ExpiresAt <= e.clock.now.Unix() {
		t.Fatalf("requests = %+v, want attempt 2 with an expiry in the future", seen)
	}
	e.succeed(req.OperationID, 2)
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedSucceeded || listed[0].Status.RelativePath != testPath {
		t.Errorf("succeeded = %+v", listed)
	}
}

func TestACloneIsRequestedWithTheSourcePath(t *testing.T) {
	e := newEnv(t)
	id, src := newID(), newID()
	source := folder(src)
	source.RelativePath = "ef/gh/source"
	req := vfolder.CloneRequest{OperationID: vfolder.OperationID(vfolder.OperationCloneFolder, id), Source: source, Folder: folder(id), MaxQuotaScopeSize: 5}
	st, err := e.client.CloneFolder(t.Context(), req)
	wantRunning(t, st, err)
	if seen := e.server.Seen(); len(seen) != 1 || seen[0].Operation != storageproxy.OperationCloneFolder || seen[0].CloneSource != "ef/gh/source" || seen[0].RequesterUID != 1000 {
		t.Errorf("requests = %+v", seen)
	}

	noPath := req
	noPath.Source.RelativePath = ""
	if st, err := e.client.CloneFolder(t.Context(), noPath); err != nil || st.State != vfolder.ObservedFailed || st.Code != vfolder.CodeSourcePathMissing {
		t.Errorf("CloneFolder without a source path = %+v, %v, want failed", st, err)
	}
	across := req
	across.Source.VolumeName = "vol2"
	if st, err := e.client.CloneFolder(t.Context(), across); err != nil || st.State != vfolder.ObservedFailed || st.Code != vfolder.CodeCloneAcrossVolume {
		t.Errorf("CloneFolder across volumes = %+v, %v, want failed", st, err)
	}
	if n := len(e.server.Seen()); n != 1 {
		t.Errorf("requests = %d, want the one clone only", n)
	}
}

func TestARequestThatIsRefusedIsNotAskedAgain(t *testing.T) {
	e := newEnv(t)
	e.server.SetReject(400)
	st, err := e.client.CreateFolder(t.Context(), createRequest(newID()))
	if err != nil || st.State != vfolder.ObservedFailed || st.Code != storageproxyclient.CodeRejected {
		t.Errorf("CreateFolder refused with 400 = %+v, %v, want a failed status with a code", st, err)
	}
}

// The attempt of a refused request is dead, so the request made after a reset of the operation is
// the next attempt, not the refused bytes again.
func TestTheAttemptOfARefusedRequestIsDeadAndTheNextRequestIsTheNextAttempt(t *testing.T) {
	e := newEnv(t)
	id := newID()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	req := userDirectoryRequest(id, user)
	e.server.SetReject(400)
	st, err := e.client.CreateUserDirectory(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedFailed || st.Code != storageproxyclient.CodeRejected {
		t.Fatalf("CreateUserDirectory refused with 400 = %+v, %v, want a failed status", st, err)
	}
	rows, err := e.attempts.Attempts(t.Context(), []string{req.OperationID})
	if err != nil || !rows[req.OperationID].Dead || rows[req.OperationID].Number != 1 {
		t.Fatalf("attempt after the refusal = %+v, %v, want attempt 1 dead", rows[req.OperationID], err)
	}
	e.server.SetReject(0)
	st, err = e.client.CreateUserDirectory(t.Context(), req)
	wantRunning(t, st, err)
	if seen := e.server.Seen(); len(seen) != 1 || seen[0].Attempt != 2 {
		t.Fatalf("requests = %+v, want one request, attempt 2", seen)
	}
}

func TestAVolumeTheStorageProxyDoesNotOwnIsAnErrorToRetry(t *testing.T) {
	e := newEnv(t)
	e.server.SetReject(404)
	_, err := e.client.CreateFolder(t.Context(), createRequest(newID()))
	if err == nil || !strings.Contains(err.Error(), "check that the Storage Proxy") {
		t.Errorf("CreateFolder refused with 404 error = %v, want a configuration error", err)
	}
}
func TestErrorsKeepTheToken(t *testing.T) {
	e := newEnv(t)
	e.server.SetDown(true)
	_, err := e.client.CreateFolder(t.Context(), createRequest(newID()))
	if err == nil || strings.Contains(err.Error(), clienttest.Token) {
		t.Errorf("CreateFolder error = %v, want an error without the token", err)
	}
	cfg := storageproxyclient.Config{Token: clienttest.Token}
	if strings.Contains(cfg.String(), clienttest.Token) {
		t.Errorf("Config.String() = %s, want the token hidden", cfg.String())
	}
}

func TestAnUnservedVolumeIsAnError(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	req.Folder.VolumeName = "other"
	if _, err := e.client.CreateFolder(t.Context(), req); err == nil {
		t.Error("CreateFolder on a volume no Storage Proxy serves: want an error")
	}
	listed, err := e.client.ListOperations(t.Context(), []vfolder.OperationQuery{{ID: req.OperationID, Volume: "other"}})
	if err != nil || len(listed) != 1 || listed[0].Err == nil {
		t.Errorf("ListOperations on a volume no Storage Proxy serves = %+v, %v, want the error of the operation", listed, err)
	}
	if e.client.Serves("other") || !e.client.Serves(clienttest.Volume) {
		t.Error("Serves is wrong")
	}
}

func TestTheKeysAreReadAgainAfterTheRefreshTimeAndKeptWhenTheReadFails(t *testing.T) {
	e := newEnv(t)
	c, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, e.keys, storageproxyclient.Options{Now: e.clock.Now, KeyRefresh: time.Minute, Attempts: e.attempts})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := c.CreateFolder(t.Context(), createRequest(newID())); err != nil {
			t.Fatal(err)
		}
	}
	if e.keys.calls != 1 {
		t.Fatalf("key reads = %d, want 1 within the refresh time", e.keys.calls)
	}
	e.clock.advance(2 * time.Minute)
	if _, err := c.CreateFolder(t.Context(), createRequest(newID())); err != nil {
		t.Fatal(err)
	}
	if e.keys.calls != 2 {
		t.Fatalf("key reads = %d, want 2 after the refresh time", e.keys.calls)
	}

	// The read fails after the refresh time: the keys read before stay in use.
	e.keys.fail = true
	e.clock.advance(2 * time.Minute)
	if _, err := c.CreateFolder(t.Context(), createRequest(newID())); err != nil {
		t.Errorf("CreateFolder with the cached keys while the read fails: %v", err)
	}
	if e.keys.calls != 3 {
		t.Errorf("key reads = %d, want 3: the read is tried again", e.keys.calls)
	}
	// A read that failed is not tried again before the refresh time.
	if _, err := c.CreateFolder(t.Context(), createRequest(newID())); err != nil {
		t.Fatal(err)
	}
	if e.keys.calls != 3 {
		t.Errorf("key reads = %d, want 3: a failed read waits for the refresh time", e.keys.calls)
	}
	// A Client that has never read the keys has nothing to fall back on.
	fresh, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, e.keys, storageproxyclient.Options{Now: e.clock.Now, Attempts: e.attempts})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.CreateFolder(t.Context(), createRequest(newID())); err == nil {
		t.Error("CreateFolder with no keys: want an error")
	}
}

func TestNewChecksTheConfig(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	good := storageproxyclient.Config{ID: id, Name: "a", URL: "https://sp.example.com", Token: "t", RequesterUID: 1000, Volumes: []string{"v"}}
	keys := &staticKeys{}
	with := func(f func(*storageproxyclient.Config)) storageproxyclient.Config {
		c := good
		f(&c)
		return c
	}
	for name, tc := range map[string]struct {
		configs []storageproxyclient.Config
		keys    storageproxyclient.KeySource
		opts    storageproxyclient.Options
		ok      bool
	}{
		"good":                        {[]storageproxyclient.Config{good}, keys, storageproxyclient.Options{}, true},
		"no proxy":                    {nil, keys, storageproxyclient.Options{}, false},
		"no key source":               {[]storageproxyclient.Config{good}, nil, storageproxyclient.Options{}, false},
		"no id":                       {[]storageproxyclient.Config{with(func(c *storageproxyclient.Config) { c.ID = uuid.Nil })}, keys, storageproxyclient.Options{}, false},
		"a relative url":              {[]storageproxyclient.Config{with(func(c *storageproxyclient.Config) { c.URL = "sp.example.com" })}, keys, storageproxyclient.Options{}, false},
		"no token":                    {[]storageproxyclient.Config{with(func(c *storageproxyclient.Config) { c.Token = "" })}, keys, storageproxyclient.Options{}, false},
		"uid 0":                       {[]storageproxyclient.Config{with(func(c *storageproxyclient.Config) { c.RequesterUID = 0 })}, keys, storageproxyclient.Options{}, false},
		"no volume":                   {[]storageproxyclient.Config{with(func(c *storageproxyclient.Config) { c.Volumes = nil })}, keys, storageproxyclient.Options{}, false},
		"a volume of two":             {[]storageproxyclient.Config{good, with(func(c *storageproxyclient.Config) { c.Name = "b" })}, keys, storageproxyclient.Options{}, false},
		"a ttl over the limit":        {[]storageproxyclient.Config{good}, keys, storageproxyclient.Options{RequestTTL: 2 * time.Hour}, false},
		"no attempt store":            {[]storageproxyclient.Config{good}, keys, storageproxyclient.Options{}, false},
		"a margin under the interval": {[]storageproxyclient.Config{good}, keys, storageproxyclient.Options{HeartbeatInterval: time.Minute, HeartbeatMargin: 30 * time.Second}, false},
		"a ttl under the steps":       {[]storageproxyclient.Config{good}, keys, storageproxyclient.Options{RequestTTL: 15 * time.Minute}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if name != "no attempt store" {
				tc.opts.Attempts = &storageproxyclient.MemoryAttempts{}
			}
			_, err := storageproxyclient.New(tc.configs, tc.keys, tc.opts)
			if (err == nil) != tc.ok {
				t.Errorf("New error = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}

func userDirectoryRequest(id entity.VFolderID, user entity.UserID) vfolder.UserDirectoryRequest {
	f := folder(id)
	f.RelativePath = testPath
	return vfolder.UserDirectoryRequest{OperationID: vfolder.UserDirectoryOperationID(id, user), Folder: f, UserID: user, UID: 2001}
}

func TestCreateUserDirectorySignsTheRequestAndReportsTheStateWithNoPath(t *testing.T) {
	e := newEnv(t)
	id := newID()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	req := userDirectoryRequest(id, user)

	st, err := e.client.CreateUserDirectory(t.Context(), req)
	wantRunning(t, st, err)
	seen := e.server.Seen()
	if len(seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(seen))
	}
	got := seen[0]
	if got.Operation != storageproxy.OperationCreateUserDirectory || got.OperationID != "create_user_directory:"+id.String()+":"+user.String() ||
		got.VFolderID != id || got.QuotaScopeID != req.Folder.QuotaScopeID || got.RequesterUID != 2001 || got.Path != testPath+".users/"+user.String() {
		t.Errorf("request = %+v", got)
	}

	// The state of a user directory has no relative path, and is still a success.
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 1, storageproxy.StateSucceeded))
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || listed[0].Err != nil || listed[0].Status.State != vfolder.ObservedSucceeded {
		t.Errorf("succeeded: %+v, want a succeeded status", listed)
	}
}

func TestCreateUserDirectoryOfAFolderWithNoPathIsRefusedWithNoRequest(t *testing.T) {
	e := newEnv(t)
	id := newID()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	req := userDirectoryRequest(id, user)
	req.Folder.RelativePath = ""

	st, err := e.client.CreateUserDirectory(t.Context(), req)
	if err != nil || st.State != vfolder.ObservedFailed || st.Code != vfolder.CodeFolderPathMissing {
		t.Fatalf("status = %+v, %v, want failed with %s", st, err, vfolder.CodeFolderPathMissing)
	}
	if n := len(e.server.Seen()); n != 0 {
		t.Errorf("requests = %d, want none", n)
	}
}

func TestAFinalFailedUserDirectoryIsRequestedAgainWithTheNextAttemptOnceItsAttemptIsDead(t *testing.T) {
	e := newEnv(t)
	id := newID()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	req := userDirectoryRequest(id, user)
	if st, err := e.client.CreateUserDirectory(t.Context(), req); err != nil {
		t.Fatalf("CreateUserDirectory = %+v, %v", st, err)
	}
	e.fail(req.OperationID, 1, storageproxy.CodeOwnerMismatch)
	listed := e.list(e.client, req.OperationID)
	if len(listed) != 1 || listed[0].Status.State != vfolder.ObservedFailed || listed[0].Status.Code != storageproxy.CodeOwnerMismatch || listed[0].Resend {
		t.Fatalf("failed: %+v, want a final failed status with owner_mismatch", listed)
	}
	// Reading the final failed state marked the attempt dead: the request after a reset is the next
	// attempt.
	st, err := e.client.CreateUserDirectory(t.Context(), req)
	wantRunning(t, st, err)
	seen := e.server.Seen()
	if len(seen) != 2 || seen[1].Attempt != 2 {
		t.Fatalf("requests = %+v, want the second to be attempt 2", seen)
	}
}
