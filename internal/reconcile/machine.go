package reconcile

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// runner is one Step of a registered Machine as the loop calls it. It returns a panic of
// the Machine as an error, and a panic or an error of the Step as the failures of its rows.
type runner interface {
	entityType() entity.Type
	phase() string
	options() Options
	candidates(ctx context.Context, limit int) ([]entity.RuntimeID, error)
	// step applies the Step to the rows of ids that are in its From with its Desired.
	step(ctx context.Context, ids []entity.RuntimeID) (stepResult, error)
}

// stepResult is what one step of a part did: the targets whose row moved, and the failures
// of the rows whose Step did not commit, which the loop records.
type stepResult struct {
	moved    []entity.RuntimeID
	failures []worker.FailureRecord
}

// stepRunner is the runner of one Step of a Machine.
type stepRunner[S, D ~string] struct {
	machine Machine[S, D]
	s       Step[S, D]
	opts    Options
}

// newStepRunners returns the runners of the Steps of m. It returns an error when two Steps
// have the same (From, Desired).
func newStepRunners[S, D ~string](m Machine[S, D], opts Options) ([]runner, error) {
	steps := m.Steps()
	type key struct {
		from    S
		desired D
	}
	seen := make(map[key]struct{}, len(steps))
	runners := make([]runner, 0, len(steps))
	for _, s := range steps {
		t := s.Transition()
		k := key{from: t.From, desired: t.Desired}
		if _, dup := seen[k]; dup {
			return nil, fmt.Errorf("duplicate step (%q, %q) of %s", t.From, t.Desired, m.Type())
		}
		seen[k] = struct{}{}
		runners = append(runners, &stepRunner[S, D]{machine: m, s: s, opts: opts})
	}
	return runners, nil
}

func (r *stepRunner[S, D]) entityType() entity.Type { return r.machine.Type() }

func (r *stepRunner[S, D]) phase() string { return r.s.Transition().Phase }

func (r *stepRunner[S, D]) options() Options { return r.opts }

func (r *stepRunner[S, D]) candidates(ctx context.Context, limit int) (ids []entity.RuntimeID, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("candidates %s of %s panicked: %v", r.phase(), r.entityType(), v)
		}
	}()
	ids, err = r.s.Candidates(ctx, r.opts.Backoff, limit)
	if err != nil {
		return nil, fmt.Errorf("candidates %s of %s: %w", r.phase(), r.entityType(), err)
	}
	return ids, nil
}

func (r *stepRunner[S, D]) step(ctx context.Context, ids []entity.RuntimeID) (res stepResult, err error) {
	defer func() {
		if v := recover(); v != nil {
			res, err = stepResult{}, fmt.Errorf("step %s of %s panicked: %v", r.phase(), r.entityType(), v)
		}
	}()
	rows, err := r.current(ctx, ids)
	if err != nil {
		return stepResult{}, err
	}
	if g := r.matching(rows); len(g.rows) > 0 {
		r.apply(ctx, g, &res)
	}
	return res, nil
}

func (r *stepRunner[S, D]) current(ctx context.Context, ids []entity.RuntimeID) (rows []worker.Row[S, D], err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("current of %s panicked: %v", r.entityType(), v)
		}
	}()
	rows, err = r.machine.Current(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("current of %s: %w", r.entityType(), err)
	}
	return rows, nil
}

// stepRows are the rows one Step applies to.
type stepRows[S, D ~string] struct {
	step Step[S, D]
	rows []worker.Row[S, D]
}

// matching returns the rows in the From of the Step with its Desired. A row that moved or
// whose request changed since the scan is left out; the scan of its Step finds it.
func (r *stepRunner[S, D]) matching(rows []worker.Row[S, D]) stepRows[S, D] {
	t := r.s.Transition()
	g := stepRows[S, D]{step: r.s}
	for _, row := range rows {
		if row.State == t.From && row.Desired == t.Desired {
			g.rows = append(g.rows, row)
		}
	}
	return g
}

// apply runs the Step of g and adds its results to res.
//
// When Apply returns an error or panics, the operation did not commit. A group of more
// than one row is split in halves that apply again, so a row that keeps failing does not
// hold back the others; a single row that fails becomes a failure with no code.
//
// A result count other than the rows or an unknown result kind is a bug of the Step after
// the operation may have committed. Every row of g becomes a failure with no code.
func (r *stepRunner[S, D]) apply(ctx context.Context, g stepRows[S, D], res *stepResult) {
	t := g.step.Transition()
	results, err := r.call(ctx, g)
	if err != nil {
		if len(g.rows) > 1 && ctx.Err() == nil {
			half := len(g.rows) / 2
			r.apply(ctx, stepRows[S, D]{step: g.step, rows: g.rows[:half]}, res)
			r.apply(ctx, stepRows[S, D]{step: g.step, rows: g.rows[half:]}, res)
			return
		}
		r.fail(g, err, res)
		return
	}
	if err := r.check(t, g.rows, results); err != nil {
		r.fail(g, err, res)
		return
	}
	for i, row := range g.rows {
		if results[i].Kind == Done {
			res.moved = append(res.moved, row.ID)
		}
	}
}

// check rejects a result count other than the rows and an unknown result kind.
func (r *stepRunner[S, D]) check(t worker.Transition[S, D], rows []worker.Row[S, D], results []Result) error {
	if len(results) != len(rows) {
		return fmt.Errorf("apply %s of %s: %d results for %d rows", t.Phase, r.entityType(), len(results), len(rows))
	}
	for _, res := range results {
		switch res.Kind {
		case Done, Stale, Retry, Wait:
		default:
			return fmt.Errorf("apply %s of %s: unknown result kind %q", t.Phase, r.entityType(), res.Kind)
		}
	}
	return nil
}

// fail adds a failure of g with no code for each of its rows to res.
func (r *stepRunner[S, D]) fail(g stepRows[S, D], err error, res *stepResult) {
	t := g.step.Transition()
	for _, row := range g.rows {
		res.failures = append(res.failures, worker.FailureRecord{
			Target:  row.ID,
			Failure: worker.Failure{State: string(row.State), To: target(t), Phase: t.Phase, Message: err.Error()},
		})
	}
}

// call runs the Step of g and returns a panic as an error.
func (r *stepRunner[S, D]) call(ctx context.Context, g stepRows[S, D]) (results []Result, err error) {
	t := g.step.Transition()
	defer func() {
		if v := recover(); v != nil {
			results, err = nil, fmt.Errorf("apply %s of %s panicked: %v", t.Phase, r.entityType(), v)
		}
	}()
	results, err = g.step.Apply(ctx, g.rows)
	if err != nil {
		return nil, fmt.Errorf("apply %s of %s: %w", t.Phase, r.entityType(), err)
	}
	return results, nil
}

// target is the to_state of t: To, or Desired when t removes the row.
func target[S, D ~string](t worker.Transition[S, D]) string {
	if t.Removes {
		return string(t.Desired)
	}
	return string(t.To)
}

// Register adds the Machine m with its Options to w. Call it before Run, not at the same
// time. It returns an error when Run has started, when the Options are out of range, when
// the entity type is already registered or when two Steps have the same (From, Desired).
func Register[S, D ~string](w *Worker, m Machine[S, D], opts Options) error {
	t := m.Type()
	if w.started.Load() {
		return fmt.Errorf("register %s: the worker is running", t)
	}
	if err := opts.Validate(); err != nil {
		return fmt.Errorf("options of %s: %w", t, err)
	}
	for _, r := range w.types {
		if r.t == t {
			return fmt.Errorf("duplicate machine of %s", t)
		}
	}
	runners, err := newStepRunners(m, opts)
	if err != nil {
		return err
	}
	w.types = append(w.types, typeRunners{t: t, runners: runners})
	return nil
}

// Validate reports an Options out of range, as Register does.
func (o Options) Validate() error {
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
