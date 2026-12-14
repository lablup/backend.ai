package reconcile

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// runner is a registered Machine as the loop calls it. It returns a panic of the Machine as
// an error, and a panic or an error of a Step as a Retry.
type runner interface {
	entityType() entity.Type
	options() Options
	candidates(ctx context.Context, limit int) ([]entity.RuntimeID, error)
	// step applies the Step that matches the row of id once. applied is false when there is
	// no row, no request or no matching Step.
	step(ctx context.Context, id entity.RuntimeID) (res Result, applied bool, err error)
}

// machineRunner is the runner of a Machine.
type machineRunner[S, D ~string] struct {
	machine Machine[S, D]
	opts    Options
	steps   []Step[S, D]
}

// newMachineRunner returns an error when two Steps of m have the same (From, Desired).
func newMachineRunner[S, D ~string](m Machine[S, D], opts Options) (*machineRunner[S, D], error) {
	steps := m.Steps()
	type key struct {
		from    S
		desired D
	}
	seen := make(map[key]struct{}, len(steps))
	for _, s := range steps {
		t := s.Transition()
		k := key{from: t.From, desired: t.Desired}
		if _, dup := seen[k]; dup {
			return nil, fmt.Errorf("duplicate step (%q, %q) of %s", t.From, t.Desired, m.Type())
		}
		seen[k] = struct{}{}
	}
	return &machineRunner[S, D]{machine: m, opts: opts, steps: steps}, nil
}

func (r *machineRunner[S, D]) entityType() entity.Type { return r.machine.Type() }

func (r *machineRunner[S, D]) options() Options { return r.opts }

func (r *machineRunner[S, D]) candidates(ctx context.Context, limit int) (ids []entity.RuntimeID, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("candidates of %s panicked: %v", r.entityType(), v)
		}
	}()
	ids, err = r.machine.Candidates(ctx, r.opts.Backoff, limit)
	if err != nil {
		return nil, fmt.Errorf("candidates of %s: %w", r.entityType(), err)
	}
	return ids, nil
}

func (r *machineRunner[S, D]) step(ctx context.Context, id entity.RuntimeID) (res Result, applied bool, err error) {
	defer func() {
		if v := recover(); v != nil {
			res, applied, err = Result{}, false, fmt.Errorf("step of %s panicked: %v", id.Type, v)
		}
	}()
	row, ok, err := r.current(ctx, id)
	if err != nil {
		return Result{}, false, err
	}
	if !ok || row.Desired == "" {
		return Result{Kind: Done}, false, nil
	}
	s, found := r.match(row)
	if !found {
		slog.WarnContext(ctx, "no step matches the row", "type", id.Type, "id", id.UUID, "state", row.State, "desired", row.Desired)
		return Result{Kind: Done}, false, nil
	}
	res = r.apply(ctx, s, row)
	if res.Kind == Retry {
		t := s.Transition()
		res.Failure.State = string(row.State)
		res.Failure.To = target(t)
	}
	return res, true, nil
}

func (r *machineRunner[S, D]) current(ctx context.Context, id entity.RuntimeID) (row worker.Row[S, D], ok bool, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("current of %s panicked: %v", id.Type, v)
		}
	}()
	row, ok, err = r.machine.Current(ctx, id)
	if err != nil {
		return row, false, fmt.Errorf("current of %s: %w", id.Type, err)
	}
	return row, ok, nil
}

// apply runs s on row. An error, a panic or an unknown result kind is a Retry with no code.
func (r *machineRunner[S, D]) apply(ctx context.Context, s Step[S, D], row worker.Row[S, D]) (res Result) {
	t := s.Transition()
	defer func() {
		if v := recover(); v != nil {
			res = failed(t.Phase, fmt.Errorf("apply %s of %s panicked: %v", t.Phase, row.ID.Type, v))
		}
	}()
	res, err := s.Apply(ctx, row)
	if err != nil {
		return failed(t.Phase, fmt.Errorf("apply %s of %s: %w", t.Phase, row.ID.Type, err))
	}
	switch res.Kind {
	case Done, Stale, Retry:
		return res
	}
	return failed(t.Phase, fmt.Errorf("apply %s of %s: unknown result kind %q", t.Phase, row.ID.Type, res.Kind))
}

// match returns the Step whose From is the state and Desired is the desired state of row.
func (r *machineRunner[S, D]) match(row worker.Row[S, D]) (Step[S, D], bool) {
	for _, s := range r.steps {
		if t := s.Transition(); t.From == row.State && t.Desired == row.Desired {
			return s, true
		}
	}
	return nil, false
}

// target is the to_state of t: To, or Desired when t removes the row.
func target[S, D ~string](t worker.Transition[S, D]) string {
	if t.Removes {
		return string(t.Desired)
	}
	return string(t.To)
}

// failed is the Retry of an unexpected failure.
func failed(phase string, err error) Result {
	return Result{Kind: Retry, Failure: worker.Failure{Phase: phase, Message: err.Error()}}
}

// Register adds the Machine m with its Options to w. Call it before Run, not at the same
// time. It returns an error when Run has started, when the Options are out of range, when the entity type is already registered
// or when two Steps have the same (From, Desired).
func Register[S, D ~string](w *Worker, m Machine[S, D], opts Options) error {
	t := m.Type()
	if w.started.Load() {
		return fmt.Errorf("register %s: the worker is running", t)
	}
	if err := opts.validate(); err != nil {
		return fmt.Errorf("options of %s: %w", t, err)
	}
	for _, r := range w.job.all {
		if r.entityType() == t {
			return fmt.Errorf("duplicate machine of %s", t)
		}
	}
	r, err := newMachineRunner(m, opts)
	if err != nil {
		return err
	}
	w.job.all = append(w.job.all, r)
	return nil
}

func (o Options) validate() error {
	switch {
	case o.Workers < 1:
		return fmt.Errorf("workers must be at least 1: %d", o.Workers)
	case o.Batch < 1:
		return fmt.Errorf("batch must be at least 1: %d", o.Batch)
	case o.Backoff.Base <= 0:
		return fmt.Errorf("backoff base must be positive: %s", o.Backoff.Base)
	case o.Backoff.Max < o.Backoff.Base:
		return fmt.Errorf("backoff max %s is less than the base %s", o.Backoff.Max, o.Backoff.Base)
	case o.PollInterval <= 0:
		return fmt.Errorf("poll interval must be positive: %s", o.PollInterval)
	case o.ScanGap <= 0:
		return fmt.Errorf("scan gap must be positive: %s", o.ScanGap)
	}
	return nil
}
