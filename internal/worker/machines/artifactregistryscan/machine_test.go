package artifactregistryscanmachine_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	artifactregistryscanmachine "github.com/lablup/backend.ai/internal/worker/machines/artifactregistryscan"
)

// scan is a scan row of the in-memory store.
type scan struct {
	state    artifactregistry.ScanState
	observed string
	report   []byte
	timedOut bool
}

type memStore struct {
	rows     map[uuid.UUID]*scan
	failures []string
}

func newStore() *memStore { return &memStore{rows: map[uuid.UUID]*scan{}} }

func (m *memStore) add(state artifactregistry.ScanState) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	m.rows[id] = &scan{state: state}
	return id
}

func (m *memStore) ids(match func(*scan) bool) []uuid.UUID {
	var out []uuid.UUID
	for id, s := range m.rows {
		if match(s) {
			out = append(out, id)
		}
	}
	return out
}

func (m *memStore) Current(_ context.Context, ids []uuid.UUID) ([]artifactregistryscanmachine.Row, error) {
	var out []artifactregistryscanmachine.Row
	for _, id := range ids {
		if s, ok := m.rows[id]; ok {
			out = append(out, artifactregistryscanmachine.Row{
				ID:    entity.RuntimeID{Type: artifactregistry.ScanType(), UUID: id},
				State: s.state, Desired: artifactregistry.ScanDesiredSucceeded,
			})
		}
	}
	return out, nil
}

func (m *memStore) BeginCandidates(context.Context, time.Duration, time.Duration, int) ([]uuid.UUID, error) {
	return m.ids(func(s *scan) bool { return s.state == artifactregistry.ScanPending }), nil
}

func (m *memStore) FinishCandidates(context.Context, time.Duration, time.Duration, int) ([]uuid.UUID, error) {
	return m.ids(func(s *scan) bool { return s.state == artifactregistry.ScanRunning && s.observed == "succeeded" }), nil
}

func (m *memStore) FailCandidates(context.Context, time.Duration, artifactregistry.Window) ([]uuid.UUID, error) {
	return m.ids(func(s *scan) bool {
		return s.state == artifactregistry.ScanRunning && (s.observed == "failed" || (s.observed != "succeeded" && s.timedOut))
	}), nil
}

func (m *memStore) StartCandidates(_ context.Context, skip []uuid.UUID, _ artifactregistry.Window) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range m.ids(func(s *scan) bool { return s.state == artifactregistry.ScanRunning && s.observed == "" }) {
		if !slices.Contains(skip, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *memStore) move(ids []uuid.UUID, from, to artifactregistry.ScanState) []uuid.UUID {
	var out []uuid.UUID
	for _, id := range ids {
		if s := m.rows[id]; s != nil && s.state == from {
			s.state = to
			out = append(out, id)
		}
	}
	return out
}

func (m *memStore) Begin(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return m.move(ids, artifactregistry.ScanPending, artifactregistry.ScanRunning), nil
}

func (m *memStore) Finish(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var ok []uuid.UUID
	for _, id := range ids {
		if m.rows[id].observed == "succeeded" {
			ok = append(ok, id)
		}
	}
	return m.move(ok, artifactregistry.ScanRunning, artifactregistry.ScanSucceeded), nil
}

func (m *memStore) Fail(_ context.Context, ids []uuid.UUID, _ time.Duration) ([]uuid.UUID, error) {
	return m.move(ids, artifactregistry.ScanRunning, artifactregistry.ScanFailed), nil
}

func (m *memStore) Requests(_ context.Context, ids []uuid.UUID) ([]artifactregistry.ScanRequest, error) {
	var out []artifactregistry.ScanRequest
	for _, id := range ids {
		out = append(out, artifactregistry.ScanRequest{ScanID: id})
	}
	return out, nil
}

func (m *memStore) RecordFailure(_ context.Context, _ uuid.UUID, f artifactregistry.Failure) error {
	m.failures = append(m.failures, f.Phase+": "+f.Message)
	return nil
}

func (m *memStore) Report(_ context.Context, id uuid.UUID, state string, observed []byte) error {
	m.rows[id].observed, m.rows[id].report = state, observed
	return nil
}

func drive(t *testing.T, store *memStore, proxy artifactregistryscanmachine.Proxy) {
	t.Helper()
	m, err := artifactregistryscanmachine.New(store, proxy, artifactregistryscanmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	b := reconcile.Backoff{Base: time.Second, Max: time.Minute}
	asked := map[entity.RuntimeID]bool{}
	for range 20 {
		progressed := false
		for _, s := range m.Steps() {
			ids, _ := s.Candidates(t.Context(), b, 100)
			if len(ids) == 0 {
				continue
			}
			rows, _ := m.Current(t.Context(), ids)
			res, err := s.Apply(t.Context(), rows)
			if err != nil {
				t.Fatalf("Apply %s: %v", s.Transition().Phase, err)
			}
			for _, r := range res {
				progressed = progressed || r.Kind == reconcile.Done
			}
		}
		for _, a := range m.Actions() {
			var skip []entity.RuntimeID
			for id := range asked {
				skip = append(skip, id)
			}
			ids, _ := a.Candidates(t.Context(), b, skip, 100)
			if len(ids) == 0 {
				continue
			}
			rows, _ := m.Current(t.Context(), ids)
			res, err := a.Apply(t.Context(), rows)
			if err != nil {
				t.Fatalf("Apply %s: %v", a.Phase(), err)
			}
			for i, r := range res {
				if r.Kind == reconcile.Done {
					asked[rows[i].ID] = true
					progressed = true
				}
			}
		}
		if !progressed {
			return
		}
	}
	t.Fatal("the Machine did not settle")
}

func TestScanSucceedsWhenTheProxyReportsTheResult(t *testing.T) {
	store := newStore()
	id := store.add(artifactregistry.ScanPending)
	drive(t, store, artifactregistryscanmachine.Fake{Reporter: store})
	if s := store.rows[id]; s.state != artifactregistry.ScanSucceeded {
		t.Errorf("scan = %s, want succeeded", s.state)
	}
}

func TestScanFailsWhenTheProxyReportsAFailure(t *testing.T) {
	store := newStore()
	id := store.add(artifactregistry.ScanPending)
	drive(t, store, artifactregistryscanmachine.Fake{Reporter: store, Failure: "no access"})
	if s := store.rows[id]; s.state != artifactregistry.ScanFailed {
		t.Errorf("scan = %s, want failed", s.state)
	}
}

func TestScanFailsOnTheTimeout(t *testing.T) {
	store := newStore()
	id := store.add(artifactregistry.ScanRunning)
	store.rows[id].timedOut = true
	m, err := artifactregistryscanmachine.New(store, artifactregistryscanmachine.Unavailable{}, artifactregistryscanmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Steps() {
		if s.Transition().Phase != artifactregistry.PhaseFailScan {
			continue
		}
		ids, _ := s.Candidates(t.Context(), reconcile.Backoff{}, 10)
		rows, _ := m.Current(t.Context(), ids)
		if _, err := s.Apply(t.Context(), rows); err != nil {
			t.Fatal(err)
		}
	}
	if store.rows[id].state != artifactregistry.ScanFailed {
		t.Errorf("scan = %s, want failed", store.rows[id].state)
	}
}

func TestRefusedScanIsRetriedWithAFailureRow(t *testing.T) {
	store := newStore()
	id := store.add(artifactregistry.ScanRunning)
	m, err := artifactregistryscanmachine.New(store, artifactregistryscanmachine.Unavailable{}, artifactregistryscanmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := m.Current(t.Context(), []entity.RuntimeID{{Type: artifactregistry.ScanType(), UUID: id}})
	res, err := m.Actions()[0].Apply(t.Context(), rows)
	if err != nil || len(res) != 1 || res[0].Kind != reconcile.Retry || len(store.failures) != 1 {
		t.Errorf("Apply = %+v, %v, failures %v, want Retry with one failure row", res, err, store.failures)
	}
}

func TestNewChecksItsArguments(t *testing.T) {
	store := newStore()
	if _, err := artifactregistryscanmachine.New(nil, artifactregistryscanmachine.Unavailable{}, artifactregistryscanmachine.Options{}); err == nil {
		t.Error("New with no store is an error")
	}
	if _, err := artifactregistryscanmachine.New(store, nil, artifactregistryscanmachine.Options{}); err == nil {
		t.Error("New with no proxy is an error")
	}
	m, err := artifactregistryscanmachine.New(store, artifactregistryscanmachine.Unavailable{}, artifactregistryscanmachine.Options{})
	if err != nil || len(m.Steps()) != 3 || m.Type() != artifactregistry.ScanType() {
		t.Errorf("machine = %v, %v", m, err)
	}
}
