package notificationjob_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	notificationjob "github.com/lablup/backend.ai/internal/worker/notification"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time                       { return c.now }
func (c *clock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

// record is the state of a delivery in fakeStore.
type record struct {
	due      notificationdispatch.Due
	status   notificationdispatch.Status
	attempts int
	next     time.Time
	reason   string
}

// fakeStore keeps the deliveries in memory. It outlives a Job, as the database does.
type fakeStore struct {
	records []*record
	collect func(*fakeStore)
	// collectTypes sees the channel types Collect was asked for.
	collectTypes func([]string)
}

func (s *fakeStore) Collect(_ context.Context, _ time.Duration, types []string) (int, error) {
	if s.collectTypes != nil {
		s.collectTypes(types)
	}
	if s.collect != nil {
		s.collect(s)
	}
	return 0, nil
}

func (s *fakeStore) Due(_ context.Context, limit int) ([]notificationdispatch.Due, error) {
	var out []notificationdispatch.Due
	for _, r := range s.records {
		if r.status == notificationdispatch.StatusPending && len(out) < limit {
			d := r.due
			d.Attempts = r.attempts
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *fakeStore) find(ref notificationdispatch.Ref) *record {
	for _, r := range s.records {
		if r.due.Ref() == ref {
			return r
		}
	}
	return nil
}

func (s *fakeStore) Succeeded(_ context.Context, ref notificationdispatch.Ref) error {
	r := s.find(ref)
	r.status, r.attempts = notificationdispatch.StatusSucceeded, r.attempts+1
	return nil
}

func (s *fakeStore) Retry(_ context.Context, ref notificationdispatch.Ref, next time.Time, reason string) error {
	r := s.find(ref)
	r.attempts, r.next, r.reason = r.attempts+1, next, reason
	return nil
}

func (s *fakeStore) Failed(_ context.Context, ref notificationdispatch.Ref, reason string) error {
	r := s.find(ref)
	r.status, r.attempts, r.reason = notificationdispatch.StatusFailed, r.attempts+1, reason
	return nil
}

// fakeSender records the messages and fails while err is set.
type fakeSender struct {
	types []string
	sent  []notificationdispatch.Message
	err   error
}

func (f *fakeSender) Types() []string { return f.types }

func (f *fakeSender) Send(_ context.Context, m notificationdispatch.Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

func newDue() notificationdispatch.Due {
	return notificationdispatch.Due{
		HistoryID: uuid.Must(uuid.NewV7()), RuleType: notificationdispatch.RuleSessionTerminated,
		Template: "{{ .Data.session_name }} ended", Data: map[string]string{"session_name": "train"},
		Channel: notificationdispatch.Channel{Type: "webhook"},
	}
}

func newJob(t *testing.T, s *fakeStore, sender *fakeSender, opts notificationjob.Options) *notificationjob.Job {
	t.Helper()
	j, err := notificationjob.New(notificationjob.Deps{
		Store: s, Sender: sender, Renderer: notificationdispatch.NewRenderer(), Clock: &clock{now: time.Unix(1_700_000_000, 0)},
	}, opts)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// A due delivery is sent once and recorded; a new Job on the same store, as after a restart,
// does not send it again.
func TestSendsOnceAndNotAgainAfterARestart(t *testing.T) {
	s := &fakeStore{records: []*record{{due: newDue(), status: notificationdispatch.StatusPending}}}
	sender := &fakeSender{types: []string{"webhook"}}
	if err := newJob(t, s, sender, notificationjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || sender.sent[0].Body != "train ended" {
		t.Fatalf("sent = %+v, want one message \"train ended\"", sender.sent)
	}
	if r := s.records[0]; r.status != notificationdispatch.StatusSucceeded || r.attempts != 1 {
		t.Errorf("record = %+v, want succeeded after one attempt", r)
	}
	if err := newJob(t, s, sender, notificationjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 {
		t.Errorf("sent %d messages after the restart, want 1", len(sender.sent))
	}
}

// A failed send is tried again later; after the last attempt the delivery is failed.
func TestRetriesThenFails(t *testing.T) {
	s := &fakeStore{records: []*record{{due: newDue(), status: notificationdispatch.StatusPending}}}
	sender := &fakeSender{types: []string{"webhook"}, err: errors.New("down")}
	j := newJob(t, s, sender, notificationjob.Options{MaxAttempts: 3, BackoffBase: time.Minute})
	for want := 1; want <= 2; want++ {
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		r := s.records[0]
		if r.status != notificationdispatch.StatusPending || r.attempts != want || r.next.IsZero() || r.reason != "down" {
			t.Fatalf("after attempt %d: record = %+v, want pending with a next time", want, r)
		}
	}
	if err := j.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := s.records[0]; r.status != notificationdispatch.StatusFailed || r.attempts != 3 {
		t.Errorf("record = %+v, want failed after 3 attempts", r)
	}
	if len(sender.sent) != 0 {
		t.Errorf("sent = %+v, want none", sender.sent)
	}
}

// A delivery that cannot succeed is failed at once, without a send.
func TestFailsAtOnce(t *testing.T) {
	noType := newDue()
	noType.Channel.Type = "email"
	badTemplate := newDue()
	badTemplate.Template = "{{ .Data.nope }}"
	faulty := newDue()
	faulty.Fault = "the secret of the channel does not decrypt"
	s := &fakeStore{}
	for _, d := range []notificationdispatch.Due{noType, badTemplate, faulty} {
		s.records = append(s.records, &record{due: d, status: notificationdispatch.StatusPending})
	}
	sender := &fakeSender{types: []string{"webhook"}}
	if err := newJob(t, s, sender, notificationjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	for i, r := range s.records {
		if r.status != notificationdispatch.StatusFailed || r.reason == "" {
			t.Errorf("record %d = %+v, want failed with a reason", i, r)
		}
	}
	if len(sender.sent) != 0 {
		t.Errorf("sent = %+v, want none", sender.sent)
	}
}

// The pass collects first, so a delivery added by Collect is sent in the same pass.
func TestCollectsBeforeSending(t *testing.T) {
	s := &fakeStore{collect: func(s *fakeStore) {
		if len(s.records) == 0 {
			s.records = append(s.records, &record{due: newDue(), status: notificationdispatch.StatusPending})
		}
	}}
	sender := &fakeSender{types: []string{"webhook"}}
	if err := newJob(t, s, sender, notificationjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 {
		t.Errorf("sent %d messages, want 1", len(sender.sent))
	}
}

// A rule whose channel type has no sender is not collected: Types of the sender is what the
// store is asked for.
func TestCollectsForTheTypesOfTheSender(t *testing.T) {
	var got []string
	s := &fakeStore{}
	s.collectTypes = func(types []string) { got = types }
	if err := newJob(t, s, &fakeSender{types: []string{"webhook"}}, notificationjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "webhook" {
		t.Errorf("collected for %v, want [webhook]", got)
	}
}

func TestOptionsComplete(t *testing.T) {
	if _, err := (notificationjob.Options{}).Complete(); err != nil {
		t.Errorf("defaults: %v", err)
	}
	for name, o := range map[string]notificationjob.Options{
		"interval too short": {Interval: time.Millisecond},
		"negative overlap":   {Overlap: -time.Second},
		"batch too large":    {Batch: 1_000_000},
		"negative attempts":  {MaxAttempts: -1},
		"backoff inverted":   {BackoffBase: time.Hour, BackoffMax: time.Minute},
	} {
		if _, err := o.Complete(); err == nil {
			t.Errorf("%s: Complete() error = nil, want an error", name)
		}
	}
}
