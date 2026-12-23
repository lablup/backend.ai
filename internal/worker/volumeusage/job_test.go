package volumeusagejob_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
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
	old     bool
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

func (s *store) Save(ctx context.Context, t storagevolume.UsageTarget, u storagevolume.ScopeUsages) (bool, error) {
	if !s.old {
		s.saved[t.Name] = u
	}
	return !s.old, s.End(ctx, t.ID, t.OperationID)
}

// proxy answers what the test sets, by volume.
type proxy struct {
	requested []string
	listings  map[string]vfolder.Listing
	reads     map[string]storagevolume.UsageRead
	down      map[string]bool
	refuse    bool
	// ids are the operation ids requested, and calls the calls made to each Storage Proxy.
	ids     []string
	calls   map[string]int
	lists   int
	volumes []string
	owners  map[string]string
	silent  map[string]bool
}

func (p *proxy) Volumes() []string { return p.volumes }

func (p *proxy) LastAnswer(volume string) (string, bool) {
	owner := p.owners[volume]
	return owner, !p.silent[owner]
}

// call records a call to the Storage Proxy of the volume and reports whether it answers.
func (p *proxy) call(volume string) bool {
	owner := p.owners[volume]
	p.calls[owner]++
	p.silent[owner] = p.down[volume]
	return !p.down[volume]
}

func (p *proxy) RefreshUsage(_ context.Context, volume, op string) (vfolder.Status, error) {
	if !p.call(volume) {
		return vfolder.Status{}, errors.New("no answer")
	}
	p.requested = append(p.requested, volume)
	p.ids = append(p.ids, op)
	if p.refuse {
		return vfolder.Status{ID: op, State: vfolder.ObservedFailed, Code: "request_rejected"}, nil
	}
	return vfolder.Status{ID: op, State: vfolder.ObservedRunning}, nil
}

func (p *proxy) ListOperations(_ context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error) {
	p.lists++
	var out []vfolder.Listing
	asked := map[string]bool{}
	for _, q := range queries {
		if owner := p.owners[q.Volume]; !asked[owner] {
			asked[owner] = true
			p.call(q.Volume)
		}
		if p.down[q.Volume] {
			out = append(out, vfolder.Listing{ID: q.ID, Err: errors.New("no answer")})
		} else if l, ok := p.listings[q.Volume]; ok {
			l.ID = q.ID
			out = append(out, l)
		}
	}
	return out, nil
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
		proxy: &proxy{listings: map[string]vfolder.Listing{}, reads: map[string]storagevolume.UsageRead{}, down: map[string]bool{},
			calls: map[string]int{}, silent: map[string]bool{}, volumes: []string{"a", "b"}, owners: map[string]string{"a": "one", "b": "two"}}}
	for _, n := range []string{"a", "b"} {
		e.addTarget(n)
	}
	job, err := volumeusagejob.New(e.store, e.proxy, volumeusagejob.Options{Interval: time.Minute}, e.clock)
	if err != nil {
		t.Fatal(err)
	}
	e.job = job
	return e
}

func (e *env) addTarget(name string) {
	e.store.targets = append(e.store.targets, &storagevolume.UsageTarget{ID: entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7())), Name: name})
}

// logs captures the warnings of the job.
func (e *env) logs() *bytes.Buffer {
	var out bytes.Buffer
	last := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelWarn})))
	e.t.Cleanup(func() { slog.SetDefault(last) })
	return &out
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

func TestAComputationToBeRequestedAgainKeepsItsOperationID(t *testing.T) {
	e := newEnv(t)
	e.pass(0)
	first := e.store.targets[0].OperationID
	// The answer of the request was lost, or the request is gone: the client says to send it again.
	e.proxy.listings["a"] = vfolder.Listing{Resend: true}
	for range 3 {
		e.proxy.ids = nil
		e.want(e.pass(time.Hour), "a")
		if !slices.Equal(e.proxy.ids, []string{first}) || e.store.targets[0].OperationID != first {
			t.Errorf("requested %v, recorded %q, want %q", e.proxy.ids, e.store.targets[0].OperationID, first)
		}
	}
}

func TestASupersededComputationIsRequestedUnderANewID(t *testing.T) {
	e := newEnv(t)
	e.pass(0)
	first := e.store.targets[0].OperationID
	e.proxy.listings["a"] = vfolder.Listing{Resend: true, Status: vfolder.Status{State: vfolder.ObservedFailed, Code: "superseded"}}
	e.want(e.pass(time.Hour), "a")
	if got := e.store.targets[0].OperationID; got == first || got == "" {
		t.Errorf("operation = %q, want a new one", got)
	}
}

func TestTheCauseOfARepeatedFailureIsLoggedOnce(t *testing.T) {
	e := newEnv(t)
	logs := e.logs()
	e.pass(0)
	failed := vfolder.Status{State: vfolder.ObservedFailed, Code: "unknown_key_version", Message: "no key of version 2"}
	for range 3 {
		e.proxy.listings["a"] = vfolder.Listing{Resend: true, Status: failed}
		e.pass(time.Minute)
		delete(e.proxy.listings, "a")
		e.pass(time.Minute)
	}
	if got := strings.Count(logs.String(), "unknown_key_version: no key of version 2"); got != 1 {
		t.Errorf("%d warnings, want 1: %s", got, logs.String())
	}
	e.proxy.listings["a"] = vfolder.Listing{Resend: true, Status: vfolder.Status{State: vfolder.ObservedFailed, Code: "interrupted"}}
	e.pass(time.Minute)
	if !strings.Contains(logs.String(), "interrupted") {
		t.Errorf("another cause is not logged: %s", logs.String())
	}
}

func TestAResultFromTheFutureIsNotStored(t *testing.T) {
	e := newEnv(t)
	logs := e.logs()
	e.pass(0)
	e.proxy.listings["a"] = succeeded()
	e.proxy.reads["a"] = storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: e.clock.now.Add(time.Hour)}}
	e.want(e.pass(time.Second))
	if len(e.store.saved) != 0 || e.store.targets[0].OperationID != "" || !strings.Contains(logs.String(), "ahead of the clock") {
		t.Fatalf("saved %v, operation %q, logs %s", e.store.saved, e.store.targets[0].OperationID, logs.String())
	}
	delete(e.proxy.listings, "a")
	e.want(e.pass(time.Minute), "a")
	e.proxy.listings["a"] = succeeded()
	// Within the skew the result is stored.
	e.proxy.reads["a"] = storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: e.clock.now.Add(30 * time.Second)}}
	e.pass(time.Second)
	if _, ok := e.store.saved["a"]; !ok {
		t.Error("the later result is not stored")
	}
}

func TestAResultThatIsNotStoredIsLogged(t *testing.T) {
	e := newEnv(t)
	logs := e.logs()
	e.pass(0)
	e.store.old = true
	e.proxy.listings["a"] = succeeded()
	e.proxy.reads["a"] = storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: e.clock.now}}
	e.pass(time.Second)
	if !strings.Contains(logs.String(), "no later than the stored one") {
		t.Errorf("logs: %s", logs.String())
	}
}

func TestOnePassAsksOnceAndASilentStorageProxyIsCalledOnce(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"c", "d"} {
		e.proxy.volumes = append(e.proxy.volumes, n)
		e.proxy.owners[n] = "one"
		e.proxy.down[n] = true
		e.addTarget(n)
	}
	e.proxy.down["a"] = true
	// The volumes a, c and d are of the silent Storage Proxy: a is the only one tried.
	e.want(e.pass(0), "b")
	if e.proxy.calls["one"] != 1 {
		t.Errorf("%d requests to the silent Storage Proxy, want 1", e.proxy.calls["one"])
	}
	e.proxy.calls, e.proxy.lists = map[string]int{}, 0
	e.pass(time.Minute)
	if e.proxy.lists != 1 || e.proxy.calls["one"] != 1 {
		t.Errorf("%d lists and %d calls to the silent Storage Proxy, want 1 and 1", e.proxy.lists, e.proxy.calls["one"])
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
