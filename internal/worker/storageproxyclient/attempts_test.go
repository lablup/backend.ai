package storageproxyclient_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient/clienttest"
)

func (e *env) saved(op string) vfolder.Attempt {
	e.t.Helper()
	got, err := e.attempts.Attempts(e.t.Context(), []string{op})
	if err != nil {
		e.t.Fatal(err)
	}
	return got[op]
}

// TestARestartAfterTheExpiredAttemptWasDeletedDoesNotSendTheOlderAttempt is the sequence in which an
// older attempt could be live again next to a newer one: the Storage Proxy worker deletes the
// expired request of attempt 1, the Client sends attempt 2 and restarts.
func TestARestartAfterTheExpiredAttemptWasDeletedDoesNotSendTheOlderAttempt(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	one := storageproxy.FileName(req.OperationID, 1)
	two := storageproxy.FileName(req.OperationID, 2)

	// The request of attempt 1 expires unrun and the Storage Proxy worker deletes it. Its heartbeat
	// is past the expiry by more than the margin.
	e.clock.advance(2 * time.Hour)
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("ListOperations with the request gone = %+v, want a resend", listed)
	}
	if e.server.HasFile(one) {
		t.Fatal("the test Storage Proxy kept the expired request of attempt 1")
	}
	wantRunning(t, mustCreate(t, e.client, req), nil)
	if !e.server.HasFile(two) {
		t.Fatal("attempt 2 was not sent")
	}

	// The Client restarts and the poll runs: attempt 1 must not be sent again.
	restarted := e.newClient()
	e.clock.advance(time.Minute)
	if listed := e.list(restarted, req.OperationID); len(listed) != 0 {
		t.Fatalf("ListOperations after the restart = %+v, want none", listed)
	}
	wantRunning(t, mustCreate(t, restarted, req), nil)
	if e.server.HasFile(one) {
		t.Error("attempt 1 is live again after the restart")
	}
	for _, r := range e.server.Seen() {
		if r.Attempt == 1 && r.ExpiresAt > e.clock.now.Unix() {
			t.Errorf("a request of attempt 1 with a live expiry was sent: %+v", r)
		}
	}
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
		t.Errorf("requests = %+v, want attempt 1 then attempt 2 only", seen)
	}
	if got := e.saved(req.OperationID); got.Number != 2 {
		t.Errorf("saved attempt = %+v, want 2", got)
	}
}

func TestARestartBetweenTheDeadMarkAndTheNextRequestTakesTheNextAttempt(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	e.clock.advance(2 * time.Hour)
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("ListOperations = %+v, want a resend", listed)
	}
	// The Client stops before it sends attempt 2.
	wantRunning(t, mustCreate(t, e.newClient(), req), nil)
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
		t.Errorf("requests = %+v, want attempt 2", seen)
	}
}

func TestTheAttemptIsSavedBeforeTheRequestAndAnUnconfirmedOneIsSentAgain(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	e.server.DropNextAnswer()
	if _, err := e.client.CreateFolder(t.Context(), req); err == nil {
		t.Fatal("CreateFolder with a lost answer: want an error")
	}
	got := e.saved(req.OperationID)
	if got.Number != 1 || !got.Unconfirmed || !got.ExpiresAt.After(e.clock.now) {
		t.Fatalf("saved = %+v, want attempt 1, unconfirmed, with an expiry in the future", got)
	}
	// The poll asks for the request again, which sends the same bytes.
	listed := e.list(e.newClient(), req.OperationID)
	if len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("ListOperations = %+v, want a resend of the unconfirmed attempt", listed)
	}
	first := e.server.File(storageproxy.FileName(req.OperationID, 1))
	wantRunning(t, mustCreate(t, e.newClient(), req), nil)
	if got := e.server.File(storageproxy.FileName(req.OperationID, 1)); !bytes.Equal(got, first) {
		t.Error("the request was sent again with other bytes")
	}
	if got := e.saved(req.OperationID); got.Unconfirmed || got.Number != 1 {
		t.Errorf("saved after the answer = %+v, want attempt 1 confirmed", got)
	}
	if listed := e.list(e.client, req.OperationID); len(listed) != 0 {
		t.Errorf("ListOperations after the answer = %+v, want none", listed)
	}
}

func TestAResendKeepsTheSavedExpiry(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	want := e.saved(req.OperationID).ExpiresAt
	e.clock.advance(15 * time.Minute)
	wantRunning(t, mustCreate(t, e.newClient(), req), nil)
	if got := e.saved(req.OperationID).ExpiresAt; !got.Equal(want) {
		t.Errorf("expiry after a resend = %v, want the saved %v", got, want)
	}
	// A 409 on a request of another expiry does not change it either.
	other := createRequest(newID())
	e.server.PutFile(storageproxy.FileName(other.OperationID, 1), []byte("other bytes"))
	wantRunning(t, mustCreate(t, e.client, other), nil)
	kept := e.saved(other.OperationID)
	e.clock.advance(time.Minute)
	wantRunning(t, mustCreate(t, e.client, other), nil)
	if got := e.saved(other.OperationID); !got.ExpiresAt.Equal(kept.ExpiresAt) || got.Unconfirmed {
		t.Errorf("saved after a conflict = %+v, want the expiry %v and confirmed", got, kept.ExpiresAt)
	}
}

func TestTheNextAttemptWaitsForTheHeartbeatMargin(t *testing.T) {
	e := newEnv(t)
	c := e.newClientWith(storageproxyclient.Options{HeartbeatMargin: 90 * time.Second})
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, c, req), nil)
	expires := e.saved(req.OperationID).ExpiresAt
	e.clock.now = expires.Add(time.Hour)

	e.server.SetHeartbeat(expires.Add(89 * time.Second))
	if listed := e.list(c, req.OperationID); len(listed) != 0 {
		t.Fatalf("heartbeat inside the margin = %+v, want none", listed)
	}
	e.server.SetHeartbeat(expires.Add(90 * time.Second))
	if listed := e.list(c, req.OperationID); len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("heartbeat past the margin = %+v, want a resend", listed)
	}
}

func TestTransientFailuresBackOffUpToTheMax(t *testing.T) {
	e := newEnv(t)
	c := e.newClientWith(storageproxyclient.Options{RetryBase: 10 * time.Second, RetryMax: 25 * time.Second})
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, c, req), nil)
	for attempt, wait := range []time.Duration{10 * time.Second, 20 * time.Second, 25 * time.Second, 25 * time.Second} {
		n := attempt + 1
		e.fail(req.OperationID, n, "unknown_key_version")
		if listed := e.list(c, req.OperationID); len(listed) != 0 {
			t.Fatalf("attempt %d: ListOperations right after the failure = %+v, want none", n, listed)
		}
		e.clock.advance(wait - time.Second)
		if listed := e.list(c, req.OperationID); len(listed) != 0 {
			t.Fatalf("attempt %d: ListOperations before the backoff %s = %+v, want none", n, wait, listed)
		}
		e.clock.advance(time.Second)
		if listed := e.list(c, req.OperationID); len(listed) != 1 || !listed[0].Resend {
			t.Fatalf("attempt %d: ListOperations after the backoff %s = %+v, want a resend", n, wait, listed)
		}
		wantRunning(t, mustCreate(t, c, req), nil)
	}
	if seen := e.server.Seen(); len(seen) != 5 || seen[4].Attempt != 5 {
		t.Errorf("requests = %d, want 5 attempts, one for each backoff", len(seen))
	}
}

// failingAttempts fails every write.
type failingAttempts struct {
	storageproxyclient.MemoryAttempts
}

func (*failingAttempts) StartAttempt(context.Context, string, vfolder.Attempt) (bool, error) {
	return false, errors.New("the operation is not registered")
}

func (*failingAttempts) SaveAttempt(context.Context, string, vfolder.Attempt) error {
	return errors.New("the operation is not registered")
}

func TestNoRequestIsSentWhenTheAttemptCannotBeSaved(t *testing.T) {
	e := newEnv(t)
	c, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, e.keys, storageproxyclient.Options{Now: e.clock.Now, Attempts: &failingAttempts{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateFolder(t.Context(), createRequest(newID())); err == nil {
		t.Error("CreateFolder with an attempt that cannot be saved: want an error")
	}
	if seen := e.server.Seen(); len(seen) != 0 {
		t.Errorf("requests = %+v, want none", seen)
	}
}

// racingAttempts runs before once, just before the first StartAttempt: another Client writes first.
type racingAttempts struct {
	*storageproxyclient.MemoryAttempts
	before func()
}

func (r *racingAttempts) StartAttempt(ctx context.Context, id string, a vfolder.Attempt) (bool, error) {
	if f := r.before; f != nil {
		r.before = nil
		f()
	}
	return r.MemoryAttempts.StartAttempt(ctx, id, a)
}

// racers are the two Clients of a test, on one attempt store.
type racers struct {
	e    *env
	a, b *storageproxyclient.Client
	req  vfolder.FolderRequest
	race *racingAttempts
}

// twoClients returns two Clients on one attempt store whose clocks are in different expiry steps,
// and the operation of a request whose attempt 1 is dead, so both plan attempt 2.
func twoClients(t *testing.T) racers {
	t.Helper()
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	e.clock.advance(2 * time.Hour)
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || !listed[0].Resend {
		t.Fatalf("ListOperations = %+v, want a resend", listed)
	}
	race := &racingAttempts{MemoryAttempts: e.attempts}
	later := func() time.Time { return e.clock.now.Add(20 * time.Minute) }
	b, err := storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, e.keys, storageproxyclient.Options{Now: later, Attempts: race})
	if err != nil {
		t.Fatal(err)
	}
	return racers{e: e, a: e.client, b: b, req: req, race: race}
}

func TestTwoClientsPlanningTheSameAttemptSendOneExpiry(t *testing.T) {
	r := twoClients(t)
	e, a, b, req, race := r.e, r.a, r.b, r.req, r.race
	// The first Client answers nothing, so its attempt stays unconfirmed when the second one loses.
	race.before = func() {
		e.server.DropNextAnswer()
		if _, err := a.CreateFolder(t.Context(), req); err == nil {
			t.Error("CreateFolder with a lost answer: want an error")
		}
	}
	wantRunning(t, mustCreate(t, b, req), nil)
	seen := e.server.Seen()
	if len(seen) != 2 || seen[1].Attempt != 2 {
		t.Fatalf("requests = %+v, want attempt 1 and one request of attempt 2", seen)
	}
	stored := e.saved(req.OperationID)
	if stored.Number != 2 || stored.Unconfirmed || stored.ExpiresAt.Unix() != seen[1].ExpiresAt {
		t.Errorf("stored = %+v, want attempt 2 confirmed with the expiry sent %d", stored, seen[1].ExpiresAt)
	}
}

func TestTheClientThatLostTheStartDoesNothingForAConfirmedAttempt(t *testing.T) {
	r := twoClients(t)
	e, a, b, req, race := r.e, r.a, r.b, r.req, r.race
	race.before = func() { wantRunning(t, mustCreate(t, a, req), nil) }
	wantRunning(t, mustCreate(t, b, req), nil)
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
		t.Fatalf("requests = %+v, want one request of attempt 2", seen)
	}
	if got := e.saved(req.OperationID); got.Number != 2 || got.Unconfirmed {
		t.Errorf("stored = %+v, want attempt 2 confirmed", got)
	}
}

func TestMemoryAttemptsStartsOnlyANewerAttemptAndKeepsTheExpiryOnSave(t *testing.T) {
	m := &storageproxyclient.MemoryAttempts{}
	at := time.Unix(1_800_000_000, 0)
	win := func(n int, expires time.Time) bool {
		ok, err := m.StartAttempt(t.Context(), "op", vfolder.Attempt{Number: n, ExpiresAt: expires})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !win(1, at) || win(1, at.Add(time.Hour)) || !win(2, at.Add(time.Minute)) || win(2, at.Add(2*time.Minute)) {
		t.Fatal("StartAttempt: want the first writer of each attempt to win and no other")
	}
	if err := m.SaveAttempt(t.Context(), "op", vfolder.Attempt{Number: 2, ExpiresAt: at.Add(time.Hour), Dead: true}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Attempts(t.Context(), []string{"op"})
	if !got["op"].Dead || !got["op"].ExpiresAt.Equal(at.Add(time.Minute)) {
		t.Errorf("stored = %+v, want dead with the first expiry", got["op"])
	}
	if err := m.SaveAttempt(t.Context(), "none", vfolder.Attempt{Number: 1}); err == nil {
		t.Error("SaveAttempt of an unknown operation: want an error")
	}
}

func TestAStaleConfirmOrUpdateDoesNotUndoADeadMarkOrTheFailures(t *testing.T) {
	m := &storageproxyclient.MemoryAttempts{}
	at := time.Unix(1_800_000_000, 0)
	next := at.Add(time.Minute)
	if won, err := m.StartAttempt(t.Context(), "op", vfolder.Attempt{Number: 1, ExpiresAt: at, Unconfirmed: true}); err != nil || !won {
		t.Fatalf("StartAttempt = %v, %v", won, err)
	}
	// The attempt is marked dead after a failed state, then a Client that read it before confirms it.
	dead := vfolder.Attempt{Number: 1, ExpiresAt: at, Dead: true, Unconfirmed: true, Failures: 2, NextAt: next}
	if err := m.SaveAttempt(t.Context(), "op", dead); err != nil {
		t.Fatal(err)
	}
	if err := m.ConfirmAttempt(t.Context(), "op", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveAttempt(t.Context(), "op", vfolder.Attempt{Number: 1, ExpiresAt: at, Unconfirmed: true}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Attempts(t.Context(), []string{"op"})
	if a := got["op"]; !a.Dead || a.Failures != 2 || !a.NextAt.Equal(next) || !a.Unconfirmed {
		t.Errorf("stored = %+v, want dead, 2 failures and the next time kept, and the confirmation of a dead attempt ignored", a)
	}
	// A live attempt is confirmed.
	if won, _ := m.StartAttempt(t.Context(), "op", vfolder.Attempt{Number: 2, ExpiresAt: at, Unconfirmed: true}); !won {
		t.Fatal("StartAttempt of attempt 2: want to win")
	}
	if err := m.ConfirmAttempt(t.Context(), "op", 2); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Attempts(t.Context(), []string{"op"}); got["op"].Unconfirmed {
		t.Errorf("stored = %+v, want attempt 2 confirmed", got["op"])
	}
}

func TestARunningStateOfTheSameAttemptKeepsItsFailuresAndAnAdoptedOneInheritsThem(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	e.fail(req.OperationID, 1, "interrupted")
	e.list(e.client, req.OperationID)
	e.clock.advance(defaultRetryBase)
	wantRunning(t, mustCreate(t, e.client, req), nil)
	if got := e.saved(req.OperationID); got.Number != 2 || got.Failures != 1 {
		t.Fatalf("saved after attempt 2 = %+v, want attempt 2 with the 1 failure inherited", got)
	}

	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 2, storageproxy.StateRunning))
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedRunning {
		t.Fatalf("running = %+v", listed)
	}
	if got := e.saved(req.OperationID); got.Failures != 1 || got.Dead || got.Unconfirmed {
		t.Errorf("saved after a running state = %+v, want the failure kept", got)
	}

	// A state of an attempt another Client requested is adopted with the failures inherited.
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 3, storageproxy.StateRunning))
	e.list(e.client, req.OperationID)
	if got := e.saved(req.OperationID); got.Number != 3 || got.Failures != 1 {
		t.Errorf("saved after the adoption = %+v, want attempt 3 with the failure inherited", got)
	}
}

func TestARunningStateOfADeadAttemptLeavesItDead(t *testing.T) {
	e := newEnv(t)
	req := createRequest(newID())
	wantRunning(t, mustCreate(t, e.client, req), nil)
	e.fail(req.OperationID, 1, "interrupted")
	e.list(e.client, req.OperationID)
	if got := e.saved(req.OperationID); !got.Dead || got.Failures != 1 {
		t.Fatalf("saved after the failure = %+v, want dead with 1 failure", got)
	}
	e.server.SetState(e.server.Signer, e.server.State(req.OperationID, 1, storageproxy.StateRunning))
	if listed := e.list(e.client, req.OperationID); len(listed) != 1 || listed[0].Status.State != vfolder.ObservedRunning {
		t.Fatalf("running = %+v", listed)
	}
	if got := e.saved(req.OperationID); !got.Dead || got.Failures != 1 {
		t.Errorf("saved after a running state of a dead attempt = %+v, want it still dead", got)
	}
}
