package artifactrevisionmachine_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	artifactrevisionmachine "github.com/lablup/backend.ai/internal/worker/machines/artifactrevision"
)

// object is the observation of one storage operation.
type object struct {
	registered bool
	state      string
	observed   []byte
}

// revision is a revision row of the in-memory store.
type revision struct {
	state, desired string
	importID       uuid.UUID
	vfolder        bool
	artifactReady  bool
	objects        map[artifactrevision.ObjectKind]*object
}

// memStore keeps revisions in memory and applies the Rules as the SQL store does.
type memStore struct {
	rows     map[uuid.UUID]*revision
	failures []string
}

func newStore() *memStore { return &memStore{rows: map[uuid.UUID]*revision{}} }

func (m *memStore) add(state, desired string, vfolder bool) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	m.rows[id] = &revision{
		state: state, desired: desired, importID: uuid.Must(uuid.NewV7()), vfolder: vfolder, artifactReady: true,
		objects: make(map[artifactrevision.ObjectKind]*object),
	}
	return id
}

func (m *memStore) Current(_ context.Context, ids []uuid.UUID) ([]artifactrevisionmachine.Row, error) {
	var out []artifactrevisionmachine.Row
	for _, id := range ids {
		if r, ok := m.rows[id]; ok {
			out = append(out, artifactrevisionmachine.Row{
				ID:    entity.RuntimeID{Type: artifactrevision.Type(), UUID: id},
				State: artifactrevision.State(r.state), Desired: artifactrevision.DesiredState(r.desired),
			})
		}
	}
	return out, nil
}

func (m *memStore) holds(rule artifactrevision.Rule, r *revision) bool {
	t := rule.Transition
	if string(t.From) != r.state || string(t.Desired) != r.desired || (rule.NeedsReady && !r.artifactReady) {
		return false
	}
	if len(rule.Observed) == 0 {
		return true
	}
	o := r.objects[rule.Object]
	return o != nil && slices.Contains(rule.Observed, o.state)
}

func (m *memStore) Candidates(_ context.Context, rule artifactrevision.Rule, _ artifactrevision.Window) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for id, r := range m.rows {
		if m.holds(rule, r) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *memStore) StartCandidates(_ context.Context, spec artifactrevision.StartSpec, skip []uuid.UUID, _ artifactrevision.Window) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for id, r := range m.rows {
		o := r.objects[spec.Kind]
		if r.state == string(spec.State) && r.desired == string(spec.Desired) && (o == nil || o.state == "") && !slices.Contains(skip, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *memStore) Apply(_ context.Context, rule artifactrevision.Rule, ids []uuid.UUID) ([]uuid.UUID, error) {
	var moved []uuid.UUID
	for _, id := range ids {
		r := m.rows[id]
		if r == nil || !m.holds(rule, r) {
			continue
		}
		r.state = string(rule.Transition.To)
		switch rule.Kind {
		case artifactrevision.Fail, artifactrevision.FinishImport:
			r.desired = ""
		case artifactrevision.FinishCleanup:
			r.desired = ""
			r.objects = make(map[artifactrevision.ObjectKind]*object)
		case artifactrevision.Move:
		}
		if rule.Registers != artifactrevision.NoObject {
			r.objects[rule.Registers] = &object{registered: true}
		}
		moved = append(moved, id)
	}
	return moved, nil
}

func (m *memStore) ImportRequests(_ context.Context, ids []uuid.UUID) ([]artifactrevision.ImportRequest, error) {
	var out []artifactrevision.ImportRequest
	for _, id := range ids {
		out = append(out, artifactrevision.ImportRequest{ImportID: m.rows[id].importID, RevisionID: id})
	}
	return out, nil
}

func (m *memStore) CleanupRequests(_ context.Context, ids []uuid.UUID) ([]artifactrevision.CleanupRequest, error) {
	var out []artifactrevision.CleanupRequest
	for _, id := range ids {
		out = append(out, artifactrevision.CleanupRequest{ImportID: m.rows[id].importID, RevisionID: id, KeepFiles: m.rows[id].vfolder})
	}
	return out, nil
}

func (m *memStore) RecordFailure(_ context.Context, _ uuid.UUID, f artifactrevision.Failure) error {
	m.failures = append(m.failures, f.Phase+": "+f.Message)
	return nil
}

// Report is the Reporter of the fake proxy.
func (m *memStore) Report(_ context.Context, k artifactrevision.ObjectKey, state string, observed []byte) error {
	kind := k.Kind
	for _, r := range m.rows {
		if r.importID == k.ImportID {
			if r.objects[kind] == nil {
				r.objects[kind] = &object{}
			}
			r.objects[kind].state, r.objects[kind].observed = state, observed
		}
	}
	return nil
}

// recordingProxy wraps a Proxy and records the cleanup requests. stall keeps an import from
// reporting.
type recordingProxy struct {
	artifactrevisionmachine.Fake
	stall    bool
	imports  int
	cleanups []artifactrevision.CleanupRequest
}

func (p *recordingProxy) StartImport(ctx context.Context, req artifactrevision.ImportRequest) error {
	p.imports++
	if p.stall {
		return nil
	}
	return p.Fake.StartImport(ctx, req)
}

func (p *recordingProxy) Cleanup(ctx context.Context, req artifactrevision.CleanupRequest) error {
	p.cleanups = append(p.cleanups, req)
	return p.Fake.Cleanup(ctx, req)
}

// drive runs the Steps and the Actions of the Machine until none of them has work, as the
// loop does after wake-ups.
func drive(t *testing.T, store *memStore, proxy artifactrevisionmachine.Proxy, opts artifactrevisionmachine.Options) {
	t.Helper()
	m, err := artifactrevisionmachine.New(store, proxy, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := t.Context()
	b := reconcile.Backoff{Base: time.Second, Max: time.Minute}
	asked := map[entity.RuntimeID]bool{}
	for range 30 {
		progressed := false
		for _, s := range m.Steps() {
			ids, err := s.Candidates(ctx, b, 100)
			if err != nil || len(ids) == 0 {
				continue
			}
			rows, _ := m.Current(ctx, ids)
			res, err := s.Apply(ctx, rows)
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
			ids, err := a.Candidates(ctx, b, skip, 100)
			if err != nil || len(ids) == 0 {
				continue
			}
			rows, _ := m.Current(ctx, ids)
			res, err := a.Apply(ctx, rows)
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

func fake(store *memStore) *recordingProxy {
	return &recordingProxy{Fake: artifactrevisionmachine.Fake{Reporter: store}}
}

func TestImportEndsAvailableWhenNoApprovalIsNeeded(t *testing.T) {
	store := newStore()
	id := store.add("scanned", "available", false)
	drive(t, store, fake(store), artifactrevisionmachine.Options{})
	if r := store.rows[id]; r.state != "available" || r.desired != "" {
		t.Errorf("revision = %s/%q, want available with no request", r.state, r.desired)
	}
}

func TestImportWaitsForApprovalWhenRequired(t *testing.T) {
	store := newStore()
	id := store.add("scanned", "available", false)
	drive(t, store, fake(store), artifactrevisionmachine.Options{RequireApproval: true})
	if r := store.rows[id]; r.state != "needs_approval" || r.desired != "" {
		t.Errorf("revision = %s/%q, want needs_approval with no request", r.state, r.desired)
	}
}

func TestFailedImportEndsFailed(t *testing.T) {
	store := newStore()
	id := store.add("scanned", "available", false)
	proxy := fake(store)
	proxy.Failure = "disk full"
	drive(t, store, proxy, artifactrevisionmachine.Options{})
	if r := store.rows[id]; r.state != "failed" || r.desired != "" {
		t.Errorf("revision = %s/%q, want failed with no request", r.state, r.desired)
	}
}

func TestCancelDuringImportCleansUpAndReturnsToScanned(t *testing.T) {
	store := newStore()
	id := store.add("scanned", "available", false)
	proxy := fake(store)
	proxy.stall = true
	drive(t, store, proxy, artifactrevisionmachine.Options{})
	if r := store.rows[id]; r.state != "pulling" {
		t.Fatalf("revision = %s, want pulling while the import has not reported", r.state)
	}
	store.rows[id].desired = "scanned"
	drive(t, store, proxy, artifactrevisionmachine.Options{})
	if len(proxy.cleanups) != 1 {
		t.Fatalf("cleanup requests = %d, want 1", len(proxy.cleanups))
	}
	if r := store.rows[id]; r.state != "scanned" || r.desired != "" {
		t.Errorf("revision = %s/%q, want scanned with no request", r.state, r.desired)
	}
}

func TestCleanupKeepsTheFilesOfAVFolder(t *testing.T) {
	store := newStore()
	id := store.add("available", "scanned", true)
	proxy := fake(store)
	drive(t, store, proxy, artifactrevisionmachine.Options{})
	if len(proxy.cleanups) != 1 || !proxy.cleanups[0].KeepFiles {
		t.Fatalf("cleanup requests = %+v, want one that keeps the files", proxy.cleanups)
	}
	if r := store.rows[id]; r.state != "scanned" {
		t.Errorf("revision = %s, want scanned", r.state)
	}
}

func TestImportOfASoftDeletedArtifactDoesNotBegin(t *testing.T) {
	store := newStore()
	id := store.add("scanned", "available", false)
	store.rows[id].artifactReady = false
	drive(t, store, fake(store), artifactrevisionmachine.Options{})
	if r := store.rows[id]; r.state != "scanned" {
		t.Errorf("revision = %s, want scanned", r.state)
	}
}

func TestRefusedImportIsRetriedWithAFailureRow(t *testing.T) {
	store := newStore()
	id := store.add("pulling", "available", false)
	m, err := artifactrevisionmachine.New(store, artifactrevisionmachine.Unavailable{}, artifactrevisionmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := m.Actions()[0]
	rows, _ := m.Current(t.Context(), []entity.RuntimeID{{Type: artifactrevision.Type(), UUID: id}})
	res, err := a.Apply(t.Context(), rows)
	if err != nil || len(res) != 1 || res[0].Kind != reconcile.Retry {
		t.Fatalf("Apply = %+v, %v, want Retry", res, err)
	}
	if len(store.failures) != 1 {
		t.Errorf("failure rows = %v, want one", store.failures)
	}
}

func TestMachineHasAStepForEachRule(t *testing.T) {
	store := newStore()
	m, err := artifactrevisionmachine.New(store, fake(store), artifactrevisionmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Steps()) != len(artifactrevision.Rules(false)) || m.Type() != artifactrevision.Type() {
		t.Errorf("steps = %d, type = %s", len(m.Steps()), m.Type())
	}
	if _, err := artifactrevisionmachine.New(nil, fake(store), artifactrevisionmachine.Options{}); err == nil {
		t.Error("New with no store is an error")
	}
	if _, err := artifactrevisionmachine.New(store, nil, artifactrevisionmachine.Options{}); err == nil {
		t.Error("New with no proxy is an error")
	}
}
