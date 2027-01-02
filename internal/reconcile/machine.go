package reconcile

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// runner is one Step of a registered Machine as the loop calls it. It returns a panic of
// the Machine as an error, and a panic or an error of the Step as the failures of its rows.
type runner interface {
	entityType() entity.Type
	phase() string
	options() Options
	// candidates returns at most limit targets. skip are targets the Action of the runner
	// asked for within Options.PollInterval; a Step ignores it.
	candidates(ctx context.Context, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error)
	// isAction reports whether the runner is an Action.
	isAction() bool
	// ordered reports whether the targets of one scan are applied together, in order.
	ordered() bool
	// step applies the Step to the rows of ids that are in its From with its Desired.
	step(ctx context.Context, ids []entity.RuntimeID) (stepResult, error)
}

// stepResult is what one step of a part did: the targets whose row moved, and the failures
// of the rows whose Step did not commit, which the loop records.
type stepResult struct {
	moved []entity.RuntimeID
	// requested are the targets an Action returned Done or Applied for.
	requested []entity.RuntimeID
	failures  []worker.FailureRecord
}

// stepRunner is the runner of one Step or one Action of a Machine. A Step applies to the
// rows in its From with its Desired; an Action applies to the rows in its state.
type stepRunner[S, D ~string] struct {
	machine Machine[S, D]
	opts    Options
	phaseOf string
	// matches reports whether a row is one the runner applies to.
	matches      func(row worker.Row[S, D]) bool
	candidatesOf func(ctx context.Context, b Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error)
	applyOf      func(ctx context.Context, rows []worker.Row[S, D]) ([]Result, error)
	// action is true for an Action: its Done moves no row, and its Applied wakes the scans.
	action bool
	// inOrder is Transition.Ordered of the Step.
	inOrder bool
}

// ActionMachine is a Machine with Actions.
type ActionMachine[S, D ~string] interface {
	Machine[S, D]
	Actions() []Action[S, D]
}

// newStepRunners returns the runners of the Steps and the Actions of m. It returns an error
// when two Steps have the same (From, Desired, phase), or when an Action has the phase of a
// Step that leaves its state or of another Action of that state. A phase is the key of the
// failure rows of a state, so two of them in one state would share the attempts and the
// retry interval; another state may reuse a phase name.
func newStepRunners[S, D ~string](m Machine[S, D], opts Options) ([]runner, error) {
	steps := m.Steps()
	type key struct {
		from    S
		desired D
		phase   string
	}
	type statePhase struct {
		state S
		phase string
	}
	seen := make(map[key]struct{}, len(steps))
	phases := make(map[statePhase]struct{}, len(steps))
	runners := make([]runner, 0, len(steps))
	for _, s := range steps {
		t := s.Transition()
		k := key{from: t.From, desired: t.Desired, phase: t.Phase}
		if _, dup := seen[k]; dup {
			return nil, fmt.Errorf("duplicate step (%q, %q, %q) of %s", t.From, t.Desired, t.Phase, m.Type())
		}
		seen[k] = struct{}{}
		phases[statePhase{state: t.From, phase: t.Phase}] = struct{}{}
		runners = append(runners, newStepRunner(m, s, opts))
	}
	am, ok := m.(ActionMachine[S, D])
	if !ok {
		return runners, nil
	}
	for _, a := range am.Actions() {
		k := statePhase{state: a.State(), phase: a.Phase()}
		if _, dup := phases[k]; dup {
			return nil, fmt.Errorf("the phase %q of an action in %q of %s is already a phase of a step or an action of that state", a.Phase(), a.State(), m.Type())
		}
		phases[k] = struct{}{}
		runners = append(runners, newActionRunner(m, a, opts))
	}
	return runners, nil
}

func newStepRunner[S, D ~string](m Machine[S, D], s Step[S, D], opts Options) *stepRunner[S, D] {
	t := s.Transition()
	return &stepRunner[S, D]{
		machine: m, opts: opts, phaseOf: t.Phase, inOrder: t.Ordered,
		matches: func(row worker.Row[S, D]) bool { return row.State == t.From && row.Desired == t.Desired },
		candidatesOf: func(ctx context.Context, b Backoff, _ []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
			return s.Candidates(ctx, b, limit)
		},
		applyOf: s.Apply,
	}
}

func newActionRunner[S, D ~string](m Machine[S, D], a Action[S, D], opts Options) *stepRunner[S, D] {
	return &stepRunner[S, D]{
		machine: m, opts: opts, phaseOf: a.Phase(), action: true,
		matches:      func(row worker.Row[S, D]) bool { return row.State == a.State() },
		candidatesOf: a.Candidates,
		applyOf:      a.Apply,
	}
}

func (r *stepRunner[S, D]) entityType() entity.Type { return r.machine.Type() }

func (r *stepRunner[S, D]) phase() string { return r.phaseOf }

func (r *stepRunner[S, D]) options() Options { return r.opts }

func (r *stepRunner[S, D]) isAction() bool { return r.action }

func (r *stepRunner[S, D]) ordered() bool { return r.inOrder }

func (r *stepRunner[S, D]) candidates(ctx context.Context, skip []entity.RuntimeID, limit int) (ids []entity.RuntimeID, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("candidates %s of %s panicked: %v", r.phase(), r.entityType(), v)
		}
	}()
	ids, err = r.candidatesOf(ctx, r.opts.Backoff, skip, limit)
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
	if rows = r.matching(rows); len(rows) > 0 {
		if r.inOrder {
			sortByID(rows, ids)
		}
		r.apply(ctx, rows, &res)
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

// matching returns the rows the runner applies to. A row that moved or whose request
// changed since the scan is left out; the scan of its Step finds it.
func (r *stepRunner[S, D]) matching(rows []worker.Row[S, D]) []worker.Row[S, D] {
	var out []worker.Row[S, D]
	for _, row := range rows {
		if r.matches(row) {
			out = append(out, row)
		}
	}
	return out
}

// sortByID sorts rows in the order of ids, which Current does not keep.
func sortByID[S, D ~string](rows []worker.Row[S, D], ids []entity.RuntimeID) {
	at := make(map[entity.RuntimeID]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	slices.SortFunc(rows, func(a, b worker.Row[S, D]) int { return cmp.Compare(at[a.ID], at[b.ID]) })
}

// apply runs the Step or the Action on rows and adds its results to res.
//
// When Apply returns an error or panics, the operation did not commit. A group of more
// than one row is split in halves that apply again, so a row that keeps failing does not
// hold back the others; a single row that fails becomes a failure with no code.
//
// A result count other than the rows or an unknown result kind is a bug of the Step after
// the operation may have committed. Every row becomes a failure with no code.
func (r *stepRunner[S, D]) apply(ctx context.Context, rows []worker.Row[S, D], res *stepResult) {
	results, err := r.call(ctx, rows)
	if err != nil {
		if len(rows) > 1 && ctx.Err() == nil {
			half := len(rows) / 2
			r.apply(ctx, rows[:half], res)
			r.apply(ctx, rows[half:], res)
			return
		}
		r.fail(rows, err, res)
		return
	}
	if err := r.check(rows, results); err != nil {
		r.fail(rows, err, res)
		return
	}
	for i, row := range rows {
		if results[i].Kind == r.wakes() {
			res.moved = append(res.moved, row.ID)
		}
		if r.action && (results[i].Kind == Done || results[i].Kind == Applied) {
			res.requested = append(res.requested, row.ID)
		}
	}
}

// wakes is the result kind that wakes the scans of the type: Done of a Step, which moved
// the row, and Applied of an Action, which changed values a Step or an Action reads.
func (r *stepRunner[S, D]) wakes() ResultKind {
	if r.action {
		return Applied
	}
	return Done
}

// check rejects a result count other than the rows, an unknown result kind and Applied from
// a Step.
func (r *stepRunner[S, D]) check(rows []worker.Row[S, D], results []Result) error {
	if len(results) != len(rows) {
		return fmt.Errorf("apply %s of %s: %d results for %d rows", r.phase(), r.entityType(), len(results), len(rows))
	}
	for _, res := range results {
		switch res.Kind {
		case Done, Stale, Retry, Wait:
		case Applied:
			if !r.action {
				return fmt.Errorf("apply %s of %s: a step does not return %q", r.phase(), r.entityType(), res.Kind)
			}
		default:
			return fmt.Errorf("apply %s of %s: unknown result kind %q", r.phase(), r.entityType(), res.Kind)
		}
	}
	return nil
}

// fail adds a failure with no code for each of rows to res.
func (r *stepRunner[S, D]) fail(rows []worker.Row[S, D], err error, res *stepResult) {
	for _, row := range rows {
		res.failures = append(res.failures, worker.FailureRecord{
			Target:  row.ID,
			Failure: worker.Failure{State: string(row.State), Phase: r.phase(), Message: err.Error()},
		})
	}
}

// call runs the Step or the Action on rows and returns a panic as an error.
func (r *stepRunner[S, D]) call(ctx context.Context, rows []worker.Row[S, D]) (results []Result, err error) {
	defer func() {
		if v := recover(); v != nil {
			results, err = nil, fmt.Errorf("apply %s of %s panicked: %v", r.phase(), r.entityType(), v)
		}
	}()
	results, err = r.applyOf(ctx, rows)
	if err != nil {
		return nil, fmt.Errorf("apply %s of %s: %w", r.phase(), r.entityType(), err)
	}
	return results, nil
}

// Register adds the Machine m with its Options to w. Call it before Run, not at the same
// time. It returns an error when Run has started, when the Options are out of range, when
// the entity type is already registered, or when the Steps and Actions are invalid
// (newStepRunners).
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
	for _, j := range w.jobs {
		if j.name == string(t) {
			return fmt.Errorf("register %s: the type is the name of a registered routine", t)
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
	case o.PollSlack <= 0 || o.PollSlack >= o.PollInterval:
		return fmt.Errorf("poll slack must be positive and less than the poll interval %s: %s", o.PollInterval, o.PollSlack)
	case o.ScanGap <= 0:
		return fmt.Errorf("scan gap must be positive: %s", o.ScanGap)
	}
	return nil
}
