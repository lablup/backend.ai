package workernetwork

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/network/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// codeRuntimeUnavailable is the error code of a request the runtime did not take.
const codeRuntimeUnavailable = "runtime_unavailable"

// Row is the state and the purge request of one network.
type Row = worker.Row[network.State, network.DesiredState]

// Store runs the transitions of the networks. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	objects *runtimeobject.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker network store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), objects: runtimeobject.New()}, nil
}

// Current returns the rows of the networks of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.NetworkID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the networks: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID.Runtime(), State: network.State(r.State), Desired: network.DesiredState(r.DesiredState)})
	}
	return out, nil
}

// Candidates returns at most sc.Limit networks in the From of t with its Desired that meet the
// condition of the transition, whose last failure row of the phase is not within the backoff.
func (s *Store) Candidates(ctx context.Context, t network.Transition, sc network.Scan) ([]entity.NetworkID, error) {
	bs, ms := sc.Base.Seconds(), sc.Maximum.Seconds()
	phase := pgtype.Text{String: t.Phase, Valid: true}
	var ids []entity.NetworkID
	var err error
	switch t.Phase {
	case network.PhaseReady:
		ids, err = s.observedCandidates(ctx, network.ObservedCreated, phase, sc)
	case network.PhaseFail:
		ids, err = s.observedCandidates(ctx, network.ObservedFailed, phase, sc)
	case network.PhaseTimeout:
		ids, err = s.q.TimedOutCandidates(ctx, s.pool, sqlgen.TimedOutCandidatesParams{TimeoutSeconds: sc.CreateTimeout.Seconds(), Lim: lim(sc.Limit)})
	case network.PhaseBeginPurge:
		ids, err = s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
			FromState: string(t.From), Phase: phase, BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(sc.Limit),
		})
	case network.PhasePurge:
		ids, err = s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
			Phase: phase, BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(sc.Limit),
		})
	default:
		return nil, fmt.Errorf("no transition %s", t.Phase)
	}
	if err != nil {
		return nil, fmt.Errorf("find the networks to %s: %w", t.Phase, err)
	}
	return ids, nil
}

func (s *Store) observedCandidates(ctx context.Context, observed network.ObservedState, phase pgtype.Text, sc network.Scan) ([]entity.NetworkID, error) {
	return s.q.ObservedCandidates(ctx, s.pool, sqlgen.ObservedCandidatesParams{
		Observed: string(observed), Phase: phase, BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	})
}

// Apply applies a transition other than the purge to the networks of ids in one transaction:
// it locks the networks in the From of t, keeps the ones that meet the condition, moves them and
// records the moves.
func (s *Store) Apply(ctx context.Context, t network.Transition, ids []entity.NetworkID, createTimeout time.Duration) (network.Outcome, error) {
	var out network.Outcome
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockNetworks(ctx, tx, sqlgen.LockNetworksParams{Ids: uuids(ids), FromState: string(t.From), DesiredState: string(t.Desired)})
		if err != nil {
			return fmt.Errorf("lock the networks: %w", err)
		}
		changes := history.Changes{}
		var met []entity.NetworkID
		reasons := map[entity.NetworkID]network.Observed{}
		switch t.Phase {
		case network.PhaseReady, network.PhaseFail:
			observed := network.ObservedCreated
			if t.Phase == network.PhaseFail {
				observed = network.ObservedFailed
			}
			rows, err := s.observed(ctx, tx, locked, observed)
			if err != nil {
				return err
			}
			for _, r := range rows {
				met = append(met, r.id)
				reasons[r.id] = r.report
			}
		case network.PhaseTimeout:
			late, err := s.q.TimedOutNetworks(ctx, tx, sqlgen.TimedOutNetworksParams{Ids: uuids(locked), TimeoutSeconds: createTimeout.Seconds()})
			if err != nil {
				return fmt.Errorf("find the networks that timed out: %w", err)
			}
			for _, id := range late {
				met = append(met, id)
				reasons[id] = network.Observed{ErrorCode: network.CodeCreateTimeout, Message: fmt.Sprintf("the first create attempt was more than %s ago", createTimeout)}
			}
		case network.PhaseBeginPurge:
			split, err := s.unreferenced(ctx, tx, locked)
			if err != nil {
				return err
			}
			met, out.Waiting = split.Moved, split.Waiting
		default:
			return fmt.Errorf("no transition %s", t.Phase)
		}
		out.Moved, err = s.q.MoveNetworks(ctx, tx, sqlgen.MoveNetworksParams{
			ToState: string(t.To), Ids: uuids(met), FromState: string(t.From), DesiredState: string(t.Desired),
		})
		if err != nil {
			return fmt.Errorf("move the networks: %w", err)
		}
		for _, id := range out.Moved {
			c := history.StateChange{Target: id.Runtime(), From: lifecycle.State(t.From), To: lifecycle.State(t.To)}
			if r, ok := reasons[id]; ok && (t.Phase == network.PhaseFail || t.Phase == network.PhaseTimeout) {
				c.Result, c.Phase, c.ErrorCode, c.Message = history.ResultFailure, t.Phase, r.ErrorCode, r.Message
			}
			changes.States = append(changes.States, c)
		}
		return s.history.Record(ctx, tx, changes)
	})
	if err != nil {
		return network.Outcome{}, fmt.Errorf("apply %s of the networks from %s: %w", t.Phase, t.From, err)
	}
	return out, nil
}

// observation is the report of the runtime of one network.
type observation struct {
	id     entity.NetworkID
	report network.Observed
}

// observed returns the locked networks whose runtime object is in the observed state, with the
// report of each.
func (s *Store) observed(ctx context.Context, tx pgx.Tx, ids []entity.NetworkID, observed network.ObservedState) ([]observation, error) {
	rows, err := s.q.ObservedNetworks(ctx, tx, sqlgen.ObservedNetworksParams{Ids: uuids(ids), Observed: string(observed)})
	if err != nil {
		return nil, fmt.Errorf("read the report of the networks: %w", err)
	}
	out := make([]observation, 0, len(rows))
	for _, r := range rows {
		var o network.Observed
		if len(r.Observed) > 0 {
			if err := json.Unmarshal(r.Observed, &o); err != nil {
				return nil, fmt.Errorf("decode the report of the network %s: %w", r.ID, err)
			}
		}
		out = append(out, observation{id: r.ID, report: o})
	}
	return out, nil
}

// unreferenced splits the networks into those no unfinished session names (Moved) and those one
// names (Waiting).
func (s *Store) unreferenced(ctx context.Context, tx pgx.Tx, ids []entity.NetworkID) (network.Outcome, error) {
	named, err := s.q.ReferencedNetworks(ctx, tx, uuids(ids))
	if err != nil {
		return network.Outcome{}, fmt.Errorf("find the networks that a session names: %w", err)
	}
	var out network.Outcome
	for _, id := range ids {
		if slices.Contains(named, id) {
			out.Waiting = append(out.Waiting, id)
		} else {
			out.Moved = append(out.Moved, id)
		}
	}
	return out, nil
}

// Purge deletes the purging networks of ids whose runtime object is deleted or missing and that
// no unfinished session names, with their graph nodes and runtime objects, and records the
// deletions. It returns the deleted ids.
func (s *Store) Purge(ctx context.Context, ids []entity.NetworkID) (network.Outcome, error) {
	var out network.Outcome
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockNetworks(ctx, tx, sqlgen.LockNetworksParams{
			Ids: uuids(ids), FromState: string(network.StatePurging), DesiredState: string(network.DesiredPurged),
		})
		if err != nil {
			return fmt.Errorf("lock the networks: %w", err)
		}
		split, err := s.unreferenced(ctx, tx, locked)
		if err != nil {
			return err
		}
		out.Waiting = split.Waiting
		gone, err := s.q.DeletedNetworks(ctx, tx, uuids(split.Moved))
		if err != nil {
			return fmt.Errorf("read the runtime objects of the networks: %w", err)
		}
		changes := history.Changes{}
		var targets []entity.RuntimeID
		for _, id := range gone {
			ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, id: id})
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			out.Moved = append(out.Moved, id)
			targets = append(targets, id.Runtime())
			changes.States = append(changes.States, history.StateChange{
				Target: id.Runtime(), From: lifecycle.State(network.StatePurging), To: lifecycle.State(lifecycle.DesiredPurged),
			})
		}
		if _, err := s.objects.PurgeTargets(ctx, tx, targets); err != nil {
			return err
		}
		return s.history.Record(ctx, tx, changes)
	})
	if err != nil {
		return network.Outcome{}, fmt.Errorf("purge the networks: %w", err)
	}
	return out, nil
}

// purger deletes one locked network for row.Purge. Purge passes only the rows it locked in
// purging with the runtime object gone and no unfinished session naming it.
type purger struct {
	q  *sqlgen.Queries
	id entity.NetworkID
}

func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteNetwork(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the network %s: %w", p.id, err)
	}
	return n == 1, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

// ActionCandidates returns at most a.Limit networks that need the request of the Action
// a.Phase, leaving out a.Skip and the networks within the backoff of a failure of the phase.
func (s *Store) ActionCandidates(ctx context.Context, a network.ActionScan) ([]entity.NetworkID, error) {
	bs, ms := a.Base.Seconds(), a.Maximum.Seconds()
	p := pgtype.Text{String: a.Phase, Valid: true}
	var ids []entity.NetworkID
	var err error
	switch a.Phase {
	case network.PhaseCreateObject:
		ids, err = s.q.CreateCandidates(ctx, s.pool, sqlgen.CreateCandidatesParams{
			Skip: uuids(a.Skip), Phase: p, BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case network.PhasePurgeObject:
		ids, err = s.q.DeleteCandidates(ctx, s.pool, sqlgen.DeleteCandidatesParams{
			Skip: uuids(a.Skip), Phase: p, BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case network.PhaseRepairObject:
		ids, err = s.q.RepairCandidates(ctx, s.pool, sqlgen.RepairCandidatesParams{
			Skip: uuids(a.Skip), Phase: p, BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	default:
		return nil, fmt.Errorf("no action %s", a.Phase)
	}
	if err != nil {
		return nil, fmt.Errorf("find the networks for %s: %w", a.Phase, err)
	}
	return ids, nil
}

// Requests returns the requests of the networks of ids. With register (the create) it also
// registers the runtime object of each network.
func (s *Store) Requests(ctx context.Context, ids []entity.NetworkID, register bool) ([]network.Request, error) {
	var out []network.Request
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := s.q.NetworksOf(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("read the networks: %w", err)
		}
		for _, r := range rows {
			out = append(out, network.Request{ID: r.ID, Name: r.Name, Driver: r.Driver, ProjectID: r.ProjectID, AllowedScope: network.AllowedScope(r.AllowedScope)})
		}
		if register {
			return s.q.RegisterObjects(ctx, tx, uuids(ids))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the requests: %w", err)
	}
	return out, nil
}

// RecordAnswers records the answers of the runtime to the requests of phase for the networks of
// ids, in one transaction. A network the runtime gave up on is observed as failed. A network with
// a failed call gets a failure row. One with none, whose last row of the phase was a failure,
// gets the completion row.
func (s *Store) RecordAnswers(ctx context.Context, a network.Answers) (network.ActionOutcome, error) {
	phase, state, ids, answers := a.Phase, a.State, a.IDs, a.List
	var out network.ActionOutcome
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		changes := history.Changes{}
		failed := map[entity.NetworkID]bool{}
		for _, a := range answers {
			switch {
			case a.Err != "":
				failed[a.ID] = true
				out.Retry = append(out.Retry, a.ID)
				changes.Failures = append(changes.Failures, history.Failure{
					Target: a.ID.Runtime(), State: lifecycle.State(state), Phase: phase, ErrorCode: cmp.Or(a.Code, codeRuntimeUnavailable), Message: a.Err,
				})
			case a.Reply.Rejected:
				body, err := json.Marshal(network.Observed{ErrorCode: a.Reply.Code, Message: a.Reply.Message})
				if err != nil {
					return fmt.Errorf("encode the reason: %w", err)
				}
				res, err := s.objects.Record(ctx, tx, runtimeobject.Report{
					Key:   runtimeobject.ObjectKey{Kind: network.ObjectKind, ID: a.ID.UUID().String()},
					State: string(network.ObservedFailed), At: time.Now(), Observed: body,
				})
				if err != nil {
					return err
				}
				if res.Changed {
					out.Applied = append(out.Applied, a.ID)
				}
			}
		}
		var clean []uuid.UUID
		for _, id := range ids {
			if !failed[id] {
				clean = append(clean, id.UUID())
			}
		}
		last, err := s.q.LastRows(ctx, tx, sqlgen.LastRowsParams{Ids: clean, Phase: pgtype.Text{String: phase, Valid: true}})
		if err != nil {
			return fmt.Errorf("read the last rows of the phase: %w", err)
		}
		for _, r := range last {
			if r.Result == string(history.ResultFailure) {
				changes.States = append(changes.States, history.StateChange{
					Target: entity.RuntimeID{Type: network.Type(), UUID: r.TargetID}, From: lifecycle.State(state), To: lifecycle.State(state),
					Result: history.ResultSuccess, Phase: phase,
				})
			}
		}
		return s.history.Record(ctx, tx, changes)
	})
	if err != nil {
		return network.ActionOutcome{}, fmt.Errorf("record the answers of %s: %w", phase, err)
	}
	return out, nil
}

// RecordObservations records what the runtime reports of networks. It returns the networks whose
// observed state changed.
func (s *Store) RecordObservations(ctx context.Context, reports []network.Report, at time.Time) ([]entity.NetworkID, error) {
	var changed []entity.NetworkID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, r := range reports {
			body, err := json.Marshal(network.Observed{Options: r.Options})
			if err != nil {
				return fmt.Errorf("encode the observation: %w", err)
			}
			res, err := s.objects.Record(ctx, tx, runtimeobject.Report{
				Key: runtimeobject.ObjectKey{Kind: network.ObjectKind, ID: r.Name}, State: string(r.State), At: at, Observed: body,
			})
			if err != nil {
				return err
			}
			if res.Changed {
				changed = append(changed, entity.NewID[entity.NetworkKind](res.Target.UUID))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("record the observations: %w", err)
	}
	return changed, nil
}

func uuids(ids []entity.NetworkID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 { return int32(min(limit, math.MaxInt32)) }
