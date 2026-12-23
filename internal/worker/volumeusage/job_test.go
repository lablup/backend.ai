package volumeusagejob_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	volumeusagejob "github.com/lablup/backend.ai/internal/worker/volumeusage"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time                       { return c.now }
func (c *clock) After(time.Duration) <-chan time.Time { return nil }

// store holds the volumes and what was saved.
type store struct {
	targets []*storagevolume.UsageTarget
	saved   map[string]storagevolume.ScopeUsages
}

func (s *store) Targets(context.Context, []string) ([]storagevolume.UsageTarget, error) {
	out := []storagevolume.UsageTarget{}
	for _, t := range s.targets {
		out = append(out, *t)
	}
	return out, nil
}

func (s *store) find(id entity.StorageVolumeID) *storagevolume.UsageTarget {
	for _, t := range s.targets {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (s *store) Begin(_ context.Context, id entity.StorageVolumeID, op string) (bool, error) {
	t := s.find(id)
	if t.OperationID != "" {
		return false, nil
	}
	t.OperationID = op
	return true, nil
}

func (s *store) End(_ context.Context, id entity.StorageVolumeID, op string) error {
	if t := s.find(id); t.OperationID == op {
		t.OperationID = ""
	}
	return nil
}

func (s *store) Save(ctx context.Context, t storagevolume.UsageTarget, u storagevolume.ScopeUsages) error {
	s.saved[t.Name] = u
	return s.End(ctx, t.ID, t.OperationID)
}

// proxy answers what the test sets, by volume.
type proxy struct {
	requested []string
	listings  map[string]vfolder.Listing
	reads     map[string]storagevolume.UsageRead
	down      map[string]bool
	refuse    bool
}

func (p *proxy) Volumes() []string { return []string{"a", "b"} }

func (p *proxy) RefreshUsage(_ context.Context, volume, op string) (vfolder.Status, error) {
	if p.down[volume] {
		return vfolder.Status{}, errors.New("no answer")
	}
	p.requested = append(p.requested, volume)
	if p.refuse {
		return vfolder.Status{ID: op, State: vfolder.ObservedFailed, Code: "request_rejected"}, nil
	}
	return vfolder.Status{ID: op, State: vfolder.ObservedRunning}, nil
}

func (p *proxy) ListOperations(_ context.Context, q []vfolder.OperationQuery) ([]vfolder.Listing, error) {
	if p.down[q[0].Volume] {
		return []vfolder.Listing{{ID: q[0].ID, Err: errors.New("no answer")}}, nil
	}
	l, ok := p.listings[q[0].Volume]
	if !ok {
		return nil, nil
	}
	l.ID = q[0].ID
	return []vfolder.Listing{l}, nil
}

func (p *proxy) ReadUsage(_ context.Context, volume string) (storagevolume.UsageRead, error) {
	r, ok := p.reads[volume]
	if !ok {
		return storagevolume.UsageRead{}, errors.New("no answer")
	}
	return r, nil
}

type env struct {
	t     *testing.T
	clock *clock
	store *store
	proxy *proxy
	job   *volumeusagejob.Job
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, clock: &clock{now: time.Unix(1_800_000_000, 0)}, store: &store{saved: map[string]storagevolume.ScopeUsages{}},
		proxy: &proxy{listings: map[string]vfolder.Listing{}, reads: map[string]storagevolume.UsageRead{}, down: map[string]bool{}}}
	for _, n := range []string{"a", "b"} {
		e.store.targets = append(e.store.targets, &storagevolume.UsageTarget{ID: entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7())), Name: n})
	}
	job, err := volumeusagejob.New(e.store, e.proxy, volumeusagejob.Options{Interval: time.Minute}, e.clock)
	if err != nil {
		t.Fatal(err)
	}
	e.job = job
	return e
}

// pass advances the clock and makes one pass.
func (e *env) pass(after time.Duration) []string {
	e.t.Helper()
	e.clock.now = e.clock.now.Add(after)
	e.proxy.requested = nil
	if err := e.job.Once(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return e.proxy.requested
}

func (e *env) want(got []string, want ...string) {
	e.t.Helper()
	if !slices.Equal(got, want) {
		e.t.Errorf("requested %v, want %v", got, want)
	}
}

func succeeded() vfolder.Listing {
	return vfolder.Listing{Status: vfolder.Status{State: vfolder.ObservedSucceeded}}
}

func TestOneRequestForEachVolumeAndIntervalWhileNoneIsRunning(t *testing.T) {
	e := newEnv(t)
	e.want(e.pass(0), "a", "b")
	e.want(e.pass(time.Second))
	// A computation that has not ended holds the next request past the interval.
	e.want(e.pass(time.Hour))
	e.proxy.listings["a"] = vfolder.Listing{Status: vfolder.Status{State: vfolder.ObservedRunning}}
	e.want(e.pass(time.Hour))
}

func TestASucceededComputationIsStoredAndTheNextWaitsForTheInterval(t *testing.T) {
	e := newEnv(t)
	e.pass(0)
	usages := storagevolume.ScopeUsages{ComputedAt: e.clock.now, Bytes: map[string]int64{"user:x": 3}}
	e.proxy.listings["a"] = succeeded()
	e.proxy.reads["a"] = storagevolume.UsageRead{Usages: usages}
	e.want(e.pass(10 * time.Second))
	if got := e.store.saved["a"].Bytes["user:x"]; got != 3 {
		t.Errorf("saved %v", e.store.saved)
	}
	delete(e.proxy.listings, "a")
	e.want(e.pass(time.Minute), "a")
}

func TestAUsageThatCannotBeUsedIsNotStored(t *testing.T) {
	e := newEnv(t)
	e.pass(0)
	e.proxy.listings["a"] = succeeded()
	e.proxy.reads["a"] = storagevolume.UsageRead{Invalid: "signature does not match"}
	// The read of b gets no answer, so its computation stays and is read again.
	e.proxy.listings["b"] = succeeded()
	e.pass(time.Second)
	if len(e.store.saved) != 0 || e.store.targets[0].OperationID != "" || e.store.targets[1].OperationID == "" {
		t.Errorf("saved %v, operations %q and %q", e.store.saved, e.store.targets[0].OperationID, e.store.targets[1].OperationID)
	}
	e.proxy.reads["b"] = storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: e.clock.now}}
	e.pass(time.Second)
	if _, ok := e.store.saved["b"]; !ok {
		t.Error("b was not stored by the next pass")
	}
}

func TestAComputationTheStorageProxyForgotIsRequestedAgain(t *testing.T) {
	e := newEnv(t)
	e.pass(0)
	first := e.store.targets[0].OperationID
	// The request is gone: the client says to send it again.
	e.proxy.listings["a"] = vfolder.Listing{Resend: true}
	e.want(e.pass(time.Hour), "a")
	if got := e.store.targets[0].OperationID; got == first || got == "" {
		t.Errorf("operation = %q, want a new one", got)
	}
}

func TestAFailedOrRefusedComputationEnds(t *testing.T) {
	e := newEnv(t)
	e.proxy.refuse = true
	e.want(e.pass(0), "a", "b")
	for _, v := range e.store.targets {
		if v.OperationID != "" {
			t.Errorf("%s keeps the refused %q", v.Name, v.OperationID)
		}
	}
	e.proxy.refuse = false
	e.want(e.pass(time.Minute), "a", "b")
	e.proxy.listings["a"] = vfolder.Listing{Status: vfolder.Status{State: vfolder.ObservedFailed, Code: "internal"}}
	e.pass(time.Second)
	if e.store.targets[0].OperationID != "" || len(e.store.saved) != 0 {
		t.Errorf("a = %q, saved %v", e.store.targets[0].OperationID, e.store.saved)
	}
}

func TestAStorageProxyThatDoesNotAnswerDoesNotStopTheOtherVolumes(t *testing.T) {
	e := newEnv(t)
	e.proxy.down["a"] = true
	e.want(e.pass(0), "b")
	e.proxy.listings["b"] = succeeded()
	e.proxy.reads["b"] = storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: e.clock.now}}
	e.want(e.pass(time.Minute), "b")
	if _, ok := e.store.saved["b"]; !ok {
		t.Error("b was not stored")
	}
}

func TestOptionsAreChecked(t *testing.T) {
	got, err := volumeusagejob.Options{}.Complete()
	if err != nil || got.Interval != 5*time.Minute || got.PollInterval != 10*time.Second {
		t.Errorf("Complete() = %+v, %v", got, err)
	}
	if _, err := (volumeusagejob.Options{Interval: time.Millisecond}).Complete(); err == nil {
		t.Error("an interval of 1ms is accepted")
	}
}
