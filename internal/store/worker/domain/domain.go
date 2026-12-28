package workerdomain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/domain/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one domain.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store runs the purge of the domains. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	wake    *wakeup.Notifier
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool, wake *wakeup.Notifier) (*Store, error) {
	switch {
	case pool == nil:
		return nil, errors.New("worker domain store: pool is required")
	case wake == nil:
		return nil, errors.New("worker domain store: wake-up notifier is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), wake: wake}, nil
}

// Current returns the rows of the domains of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.DomainID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the domains: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      r.ID.Runtime(),
			State:   lifecycle.State(r.State),
			Desired: lifecycle.DesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// BeginPurgeCandidates returns at most limit deleted domains whose purge is requested and
// whose last failure row of the phase begin_purge, after the last state change of the
// domain, is not within the backoff of base, at most maximum.
func (s *Store) BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the domains to begin the purge of: %w", err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging domains that no child names and whose last
// failure row of the phase purge, after the last state change of the domain, is not within
// the backoff of base, at most maximum.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the domains to purge: %w", err)
	}
	return ids, nil
}

// BeginPurge moves the deleted domains of ids whose purge is requested to purging, records
// the moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, ids []entity.DomainID) ([]entity.DomainID, error) {
	var moved []entity.DomainID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the domains: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateDeleted, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging domains of ids that no child names, with their permission
// graph nodes, and records the deletions.
func (s *Store) Purge(ctx context.Context, ids []entity.DomainID) (domain.PurgeResult, error) {
	var res domain.PurgeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return domain.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.DomainID) (domain.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return domain.PurgeResult{}, fmt.Errorf("lock the purging domains: %w", err)
	}
	waiting, err := s.q.WithChildren(ctx, tx, uuids(locked))
	if err != nil {
		return domain.PurgeResult{}, fmt.Errorf("find the domains with children: %w", err)
	}
	var purged []entity.DomainID
	for _, id := range without(locked, waiting) {
		ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, graph: s.graph, id: id})
		if err != nil {
			return domain.PurgeResult{}, err
		}
		if ok {
			purged = append(purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(purged, lifecycle.StatePurging, to)}); err != nil {
		return domain.PurgeResult{}, err
	}
	return domain.PurgeResult{Purged: purged, WithChildren: waiting}, nil
}

func changes(ids []entity.DomainID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

func without(ids, drop []entity.DomainID) []entity.DomainID {
	skip := make(map[entity.DomainID]struct{}, len(drop))
	for _, id := range drop {
		skip[id] = struct{}{}
	}
	out := make([]entity.DomainID, 0, len(ids))
	for _, id := range ids {
		if _, ok := skip[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

func uuids(ids []entity.DomainID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// purger deletes one locked domain for row.Purge. It has no guard and no conflict: Purge
// passes only the domains it locked in purging and found without children.
type purger struct {
	q     *sqlgen.Queries
	graph *graph.Writer
	id    entity.DomainID
}

// Purge deletes the app config fragments of the domain with their nodes, then the domain.
func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	fragments, err := p.q.DeleteDomainFragments(ctx, tx, uuid.NullUUID{UUID: p.id.UUID(), Valid: true})
	if err != nil {
		return false, fmt.Errorf("delete the app config fragments of the domain %s: %w", p.id, err)
	}
	for _, f := range fragments {
		if err := p.graph.Teardown(ctx, tx, f.Runtime()); err != nil {
			return false, err
		}
	}
	n, err := p.q.DeleteDomain(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the domain %s: %w", p.id, err)
	}
	return n == 1, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

// RequestChildrenCandidates returns at most limit purging domains that have a project or a
// user whose purge is not requested yet and whose last failure row of the phase
// request_children, after the last state change, is not within the backoff of base, at most
// maximum.
func (s *Store) RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	ids, err := s.q.RequestChildrenCandidates(ctx, s.pool, sqlgen.RequestChildrenCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the domains to request the children of: %w", err)
	}
	return ids, nil
}

// RequestChildren sets desired_state purged on the projects and the users of each domain of
// ids that have no request, records each change and returns the domains whose children
// changed.
func (s *Store) RequestChildren(ctx context.Context, ids []entity.DomainID) ([]entity.DomainID, error) {
	var changed []entity.DomainID
	woken := map[entity.Type]bool{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("lock the purging domains: %w", err)
		}
		for _, id := range locked {
			// Users before projects, the order in which the writes that hold both lock them.
			users, err := s.q.RequestUsersPurge(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("request the purge of the users of the domain %s: %w", id, err)
			}
			projects, err := s.q.RequestProjectsPurge(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("request the purge of the projects of the domain %s: %w", id, err)
			}
			var targets []entity.RuntimeID
			for _, p := range projects {
				targets = append(targets, p.Runtime())
			}
			for _, u := range users {
				targets = append(targets, u.Runtime())
			}
			for _, t := range targets {
				if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
					Target: t, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged,
				}); err != nil {
					return err
				}
			}
			if len(targets) > 0 {
				changed = append(changed, id)
			}
			woken[entity.ProjectKind{}.Type()] = woken[entity.ProjectKind{}.Type()] || len(projects) > 0
			woken[entity.UserKind{}.Type()] = woken[entity.UserKind{}.Type()] || len(users) > 0
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.notify(woken)
	return changed, nil
}

// notify marks the Machine of each type of woken, after the commit: the loop of the domain
// type does not wake another type.
func (s *Store) notify(woken map[entity.Type]bool) {
	for _, t := range []entity.Type{entity.ProjectKind{}.Type(), entity.UserKind{}.Type()} {
		if woken[t] {
			s.wake.Notify(t)
		}
	}
}
