package scanmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/reconcile"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespacescan"
)

func newID() entity.ContainerRegistryNamespaceScanID {
	return entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](uuid.Must(uuid.NewV7()))
}

// fakeStore returns the facts it is given and keeps what the Machine writes.
type fakeStore struct {
	candidates []scanmachine.ID
	moved      []scanmachine.ID
	targets    []registryclient.ScanTarget
	written    bool
	err        error

	pages    []registryclient.ScanPage
	failures []registryclient.ScanFailure
	query    registryclient.ScanPageQuery
}

func (f *fakeStore) Current(context.Context, []scanmachine.ID) ([]scanmachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) BeginScanCandidates(context.Context, int) ([]scanmachine.ID, error) {
	return f.candidates, f.err
}

func (f *fakeStore) BeginScan(context.Context, []scanmachine.ID) ([]scanmachine.ID, error) {
	return f.moved, f.err
}

func (f *fakeStore) FinishScanCandidates(context.Context, int) ([]scanmachine.ID, error) {
	return f.candidates, f.err
}

func (f *fakeStore) FinishScan(context.Context, []scanmachine.ID) ([]scanmachine.ID, error) {
	return f.moved, f.err
}

func (f *fakeStore) FailScanCandidates(context.Context, time.Duration, int) ([]scanmachine.ID, error) {
	return f.candidates, f.err
}

func (f *fakeStore) FailScan(context.Context, []scanmachine.ID, time.Duration) ([]scanmachine.ID, error) {
	return f.moved, f.err
}

func (f *fakeStore) ScanPageCandidates(_ context.Context, in registryclient.ScanPageQuery) ([]scanmachine.ID, error) {
	f.query = in
	return f.candidates, f.err
}

func (f *fakeStore) Targets(context.Context, []scanmachine.ID) ([]registryclient.ScanTarget, error) {
	return f.targets, f.err
}

func (f *fakeStore) WritePage(_ context.Context, in registryclient.ScanPage) (bool, error) {
	f.pages = append(f.pages, in)
	return f.written, f.err
}

func (f *fakeStore) RecordFailures(_ context.Context, failures []registryclient.ScanFailure) error {
	f.failures = append(f.failures, failures...)
	return f.err
}

func rows(state scanmachine.State, ids ...scanmachine.ID) []scanmachine.Row {
	out := make([]scanmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, scanmachine.Row{
			ID: entity.RuntimeID{Type: registrynamespace.ScanType(), UUID: id.UUID()}, State: state, Desired: registrynamespace.ScanDesiredSucceeded,
		})
	}
	return out
}

func kinds(rs []reconcile.Result) []reconcile.ResultKind {
	out := make([]reconcile.ResultKind, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
}

func newMachine(t *testing.T, s *fakeStore, c registryclient.Scanner) *scanmachine.Machine {
	t.Helper()
	m, err := scanmachine.New(s, c, scanmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m
}

func TestNewRejectsAMissingPartOrANegativeDeadline(t *testing.T) {
	if _, err := scanmachine.New(nil, registryclient.NewFake(), scanmachine.Options{}); err == nil {
		t.Error("a nil store is accepted")
	}
	if _, err := scanmachine.New(&fakeStore{}, nil, scanmachine.Options{}); err == nil {
		t.Error("a nil scanner is accepted")
	}
	if _, err := scanmachine.New(&fakeStore{}, registryclient.NewFake(), scanmachine.Options{Deadline: -time.Second}); err == nil {
		t.Error("a negative deadline is accepted")
	}
}

func TestMachineSteps(t *testing.T) {
	m := newMachine(t, &fakeStore{}, registryclient.NewFake())
	if m.Type() != registrynamespace.ScanType() {
		t.Fatalf("Type = %s", m.Type())
	}
	var got []string
	for _, s := range m.Steps() {
		tr := s.Transition()
		got = append(got, tr.Phase+":"+string(tr.From)+">"+string(tr.To))
	}
	want := []string{"begin_scan:pending>running", "finish_scan:running>succeeded", "fail_scan:running>failed"}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
}

func TestStepsAreDoneForAMovedScanAndStaleForTheOthers(t *testing.T) {
	for _, tc := range []struct {
		phase string
		from  scanmachine.State
	}{
		{"begin_scan", registrynamespace.ScanPending},
		{"finish_scan", registrynamespace.ScanRunning},
		{"fail_scan", registrynamespace.ScanRunning},
	} {
		a, b := newID(), newID()
		s := &fakeStore{moved: []scanmachine.ID{a}}
		var step reconcile.Step[scanmachine.State, scanmachine.Desired]
		for _, st := range newMachine(t, s, registryclient.NewFake()).Steps() {
			if st.Transition().Phase == tc.phase {
				step = st
			}
		}
		got, err := step.Apply(context.Background(), rows(tc.from, a, b))
		if err != nil {
			t.Fatalf("%s: Apply: %v", tc.phase, err)
		}
		if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
			t.Fatalf("%s: results = %v, want %v", tc.phase, kinds(got), want)
		}
	}
}

func scanPage(t *testing.T, s *fakeStore, c registryclient.Scanner) reconcile.Action[scanmachine.State, scanmachine.Desired] {
	t.Helper()
	actions := newMachine(t, s, c).Actions()
	if len(actions) != 1 || actions[0].Phase() != "scan_page" || actions[0].State() != registrynamespace.ScanRunning {
		t.Fatalf("actions = %v", actions)
	}
	return actions[0]
}

func target(id scanmachine.ID) registryclient.ScanTarget {
	return registryclient.ScanTarget{ID: id, Server: registryclient.Target{Type: "harbor2", URL: "https://cr.example.com", Namespace: "library"}}
}

func TestScanPageReadsAndWritesOnePage(t *testing.T) {
	id := newID()
	img := registryclient.Image{Repository: "python", Tag: "3.12", Architecture: "x86_64", ConfigDigest: "sha256:abc", SizeBytes: 10}
	tests := []struct {
		name string
		page registryclient.Page
		want reconcile.ResultKind
	}{
		{"a page with more", registryclient.Page{Images: []registryclient.Image{img}, Next: "c1"}, reconcile.Done},
		{"the last page", registryclient.Page{Images: []registryclient.Image{img}}, reconcile.Applied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeStore{targets: []registryclient.ScanTarget{target(id)}, written: true}
			c := registryclient.NewFake()
			c.QueuePages(target(id).Server, "", tt.page)
			got, err := scanPage(t, s, c).Apply(context.Background(), rows(registrynamespace.ScanRunning, id))
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if !slices.Equal(kinds(got), []reconcile.ResultKind{tt.want}) {
				t.Fatalf("results = %v, want %v", kinds(got), tt.want)
			}
			if len(s.pages) != 1 || len(s.pages[0].Page.Images) != 1 || len(s.failures) != 0 {
				t.Fatalf("pages = %v, failures = %v", s.pages, s.failures)
			}
		})
	}
}

func TestScanPageIsStaleWhenTheScanIsNotRunningAnymore(t *testing.T) {
	id := newID()
	s := &fakeStore{targets: []registryclient.ScanTarget{target(id)}, written: false}
	got, err := scanPage(t, s, registryclient.NewFake()).Apply(context.Background(), rows(registrynamespace.ScanRunning, id, newID()))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Stale, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestScanPageRetriesAFailedReadAndStopsOnAStop(t *testing.T) {
	retry, stop := newID(), newID()
	s := &fakeStore{targets: []registryclient.ScanTarget{target(retry), target(stop)}, written: true}
	c := &byReference{
		retry: errors.New("registry unreachable"),
		stop:  &registryclient.Stop{Code: registryclient.StopAuth, Message: "bad credential"},
	}
	s.targets[0].Reference, s.targets[1].Reference = "retry", "stop"
	got, err := scanPage(t, s, c).Apply(context.Background(), rows(registrynamespace.ScanRunning, retry, stop))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Retry, reconcile.Applied}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if len(s.pages) != 0 {
		t.Fatalf("a failed read wrote %d pages", len(s.pages))
	}
	if len(s.failures) != 2 || s.failures[0].Code != "scan_failed" || s.failures[1].Code != registryclient.StopAuth {
		t.Fatalf("failures = %+v", s.failures)
	}
}

// byReference fails the read of the reference "retry" and stops the one of "stop".
type byReference struct {
	retry error
	stop  *registryclient.Stop
}

func (c *byReference) ScanPage(_ context.Context, req registryclient.ScanRequest) (registryclient.Page, error) {
	if req.Reference == "retry" {
		return registryclient.Page{}, c.retry
	}
	return registryclient.Page{Stop: c.stop}, nil
}

func TestScanPagePassesTheDeadlineAndTheSkippedToTheStore(t *testing.T) {
	skip := newID()
	s := &fakeStore{candidates: []scanmachine.ID{newID()}}
	m, err := scanmachine.New(s, registryclient.NewFake(), scanmachine.Options{Deadline: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Actions()[0].Candidates(context.Background(), reconcile.Backoff{Base: time.Second, Max: time.Minute}, []entity.RuntimeID{{Type: registrynamespace.ScanType(), UUID: skip.UUID()}}, 3)
	if err != nil || len(got) != 1 {
		t.Fatalf("candidates = %v, %v", got, err)
	}
	q := s.query
	if q.Deadline != 5*time.Minute || q.Base != time.Second || q.Max != time.Minute || q.Limit != 3 || !slices.Equal(q.Skip, []scanmachine.ID{skip}) {
		t.Fatalf("query = %+v", q)
	}
}

func TestAStoreErrorIsReturned(t *testing.T) {
	boom := errors.New("boom")
	s := &fakeStore{err: boom}
	m := newMachine(t, s, registryclient.NewFake())
	if _, err := m.Steps()[0].Apply(context.Background(), rows(registrynamespace.ScanPending, newID())); !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
}

func TestUnconfiguredRegistryStops(t *testing.T) {
	id := newID()
	s := &fakeStore{targets: []registryclient.ScanTarget{target(id)}, written: true}
	got, err := scanPage(t, s, registryclient.Unconfigured{}).Apply(context.Background(), rows(registrynamespace.ScanRunning, id))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if len(s.failures) != 1 || s.failures[0].Code != registryclient.StopUnconfigured {
		t.Fatalf("failures = %+v", s.failures)
	}
}
