package sessionmachine_test

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// runningStore holds running kernels, scanned in the order of their ids.
type runningStore struct {
	*fakeStore
	kernels  []entity.KernelID
	recorded chan string
}

func (s runningStore) KernelCandidates(context.Context, session.KernelTransition, session.Scan) ([]entity.KernelID, error) {
	return nil, nil
}

func (s runningStore) ObserveCandidates(_ context.Context, o session.ObserveScan) ([]entity.KernelID, error) {
	var out []entity.KernelID
	for _, k := range s.kernels {
		if !slices.Contains(o.Skip, k) && len(out) < o.Limit {
			out = append(out, k)
		}
	}
	return out, nil
}

func (s runningStore) CurrentKernels(_ context.Context, ids []entity.KernelID) ([]sessionmachine.KernelRow, error) {
	out := make([]sessionmachine.KernelRow, len(ids))
	for i, k := range ids {
		out[i] = sessionmachine.KernelRow{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: session.KernelRunning}
	}
	return out, nil
}

func (s runningStore) KernelTargets(_ context.Context, ids []entity.KernelID) ([]session.KernelTarget, error) {
	out := make([]session.KernelTarget, len(ids))
	for i, k := range ids {
		out[i] = session.KernelTarget{Name: k.String()}
	}
	return out, nil
}

func (s runningStore) RecordObservations(_ context.Context, reports []session.KernelReport) ([]entity.KernelID, error) {
	for _, r := range reports {
		s.recorded <- r.Name
	}
	return nil, nil
}

// absentRuntime reports every kernel absent from its cache and tells the names it is asked to
// confirm.
type absentRuntime struct {
	*fakeRuntime
	asked chan string
}

func (r absentRuntime) Observe(_ context.Context, targets []session.KernelTarget) ([]session.KernelReport, error) {
	out := make([]session.KernelReport, len(targets))
	for i, t := range targets {
		out[i] = session.KernelReport{Name: t.Name, State: session.ObservedAbsent, At: time.Now()}
	}
	return out, nil
}

func (r absentRuntime) ConfirmAbsent(ctx context.Context, targets []session.KernelTarget) ([]session.KernelAbsence, error) {
	for _, t := range targets {
		select {
		case r.asked <- t.Name:
		default:
		}
	}
	return r.fakeRuntime.ConfirmAbsent(ctx, targets)
}

type grant struct{}

func (grant) TryAcquire(_ context.Context, name, holder string, _ time.Duration) (worker.Lease, bool, error) {
	return worker.Lease{Name: name, Holder: holder, Term: 1}, true, nil
}
func (grant) Renew(context.Context, worker.Lease, time.Duration) (bool, error) { return true, nil }
func (grant) Release(context.Context, worker.Lease) error                      { return nil }

// More kernels than one scan takes cannot be read. They do not keep the scans to themselves: the
// kernel after them is observed, and they are read again later.
func TestKernelsThatCannotBeReadDoNotHoldTheScans(t *testing.T) {
	kernels := []entity.KernelID{newKernel(), newKernel(), newKernel(), newKernel()}
	slices.SortFunc(kernels, func(a, b entity.KernelID) int {
		x, y := uuid.UUID(a.UUID()), uuid.UUID(b.UUID())
		return bytes.Compare(x[:], y[:])
	})
	last := kernels[3].String()
	store := runningStore{fakeStore: &fakeStore{}, kernels: kernels, recorded: make(chan string, 16)}
	rt := absentRuntime{
		fakeRuntime: &fakeRuntime{unread: []string{kernels[0].String(), kernels[1].String(), kernels[2].String()}},
		asked:       make(chan string, 64),
	}
	set, err := sessionmachine.Actions(store, rt)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(set.Kernels, func(a reconcile.Action[session.KernelState, session.KernelDesired]) bool {
		return a.State() == session.KernelRunning && a.Phase() == session.PhaseObserve
	})
	m, err := sessionmachine.NewKernel(store, set.Kernels[i])
	if err != nil {
		t.Fatal(err)
	}
	w, err := reconcile.NewWorker(reconcile.Config{Holder: "w", LeaseTTL: time.Minute}, reconcile.Deps{
		Leases: grant{}, Notifications: make(chan worker.Notification), Failures: noFailures{}, Clock: reconcile.SystemClock{},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = reconcile.Register(w, m, reconcile.Options{
		Workers: 1, Batch: 2, Backoff: reconcile.Backoff{Base: time.Second, Max: time.Second},
		PollInterval: 500 * time.Millisecond, PollSlack: time.Millisecond, ScanGap: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	limit := time.After(10 * time.Second)
	select {
	case name := <-store.recorded:
		if name != last {
			t.Fatalf("recorded %s, want the kernel that can be read alone", name)
		}
	case <-limit:
		t.Fatal("the kernel after those that cannot be read was not observed")
	}
	// The first one is read again.
	for times := 0; times < 2; {
		select {
		case name := <-rt.asked:
			if name == kernels[0].String() {
				times++
			}
		case <-limit:
			t.Fatal("a kernel that could not be read was not read again")
		}
	}
}
