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

func TestMemoryAttemptsKeepsTheNewerAttempt(t *testing.T) {
	m := &storageproxyclient.MemoryAttempts{}
	for _, n := range []int{2, 1} {
		if err := m.SaveAttempt(t.Context(), "op", vfolder.Attempt{Number: n}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := m.Attempts(t.Context(), []string{"op", "none"})
	if err != nil || len(got) != 1 || got["op"].Number != 2 {
		t.Errorf("Attempts = %+v, %v, want attempt 2 only", got, err)
	}
}
