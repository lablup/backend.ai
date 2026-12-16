package workercontainerregistry

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/containerregistry/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one container registry.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store runs the purge of the container registries. Build it with New.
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
		return nil, errors.New("worker containerregistry store: pool is required")
	case wake == nil:
		return nil, errors.New("worker containerregistry store: wake-up notifier is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), wake: wake}, nil
}

// Current returns the rows of the container registries of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.ContainerRegistryID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the container registries: %w", err)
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

// BeginPurgeCandidates returns at most limit ready container registries whose purge is requested and whose
// last failure row of the phase begin_purge, after the last state change of the row, is not
// within the backoff of base, at most maximum.
func (s *Store) BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ContainerRegistryID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the container registries to begin the purge of: %w", err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging container registries that a namespace does not name and whose
// last failure row of the phase purge, after the last state change of the row, is not within
// the backoff of base, at most maximum.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ContainerRegistryID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the container registries to purge: %w", err)
	}
	return ids, nil
}

// BeginPurge moves the ready container registries of ids whose purge is requested to purging, records the
// moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, ids []entity.ContainerRegistryID) ([]entity.ContainerRegistryID, error) {
	var moved []entity.ContainerRegistryID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the container registries: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateReady, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging container registries of ids that a namespace does not name, with their
// permission graph nodes, and records the deletions.
func (s *Store) Purge(ctx context.Context, ids []entity.ContainerRegistryID) (containerregistry.PurgeResult, error) {
	var res containerregistry.PurgeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return containerregistry.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.ContainerRegistryID) (containerregistry.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return containerregistry.PurgeResult{}, fmt.Errorf("lock the purging container registries: %w", err)
	}
	waiting, err := s.q.WithChildren(ctx, tx, uuids(locked))
	if err != nil {
		return containerregistry.PurgeResult{}, fmt.Errorf("find the container registries with children: %w", err)
	}
	var purged []entity.ContainerRegistryID
	for _, id := range without(locked, waiting) {
		ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, id: id})
		if err != nil {
			return containerregistry.PurgeResult{}, err
		}
		if ok {
			purged = append(purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(purged, lifecycle.StatePurging, to)}); err != nil {
		return containerregistry.PurgeResult{}, err
	}
	return containerregistry.PurgeResult{Purged: purged, WithChildren: waiting}, nil
}

func changes(ids []entity.ContainerRegistryID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

func without(ids, drop []entity.ContainerRegistryID) []entity.ContainerRegistryID {
	skip := make(map[entity.ContainerRegistryID]struct{}, len(drop))
	for _, id := range drop {
		skip[id] = struct{}{}
	}
	out := make([]entity.ContainerRegistryID, 0, len(ids))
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

func uuids(ids []entity.ContainerRegistryID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// purger deletes one locked container registry for row.Purge. It has no guard and no conflict: Purge
// passes only the container registries it locked in purging and found without children. The relations that
// refer to the row by a cascading foreign key go with it.
type purger struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryID
}

func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteContainerRegistry(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the container registry %s: %w", p.id, err)
	}
	return n == 1, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

// RequestChildrenCandidates returns at most limit purging container registries that have a namespace whose purge
// is not requested yet and whose last failure row of the phase request_children, after the
// last state change, is not within the backoff of base, at most maximum.
func (s *Store) RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ContainerRegistryID, error) {
	ids, err := s.q.RequestChildrenCandidates(ctx, s.pool, sqlgen.RequestChildrenCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the container registries to request the children of: %w", err)
	}
	return ids, nil
}

// RequestChildren sets desired_state purged on the children of each container registry of ids that have no
// request, records each change and returns the container registries whose children changed. The Machine of
// the children runs after the commit.
func (s *Store) RequestChildren(ctx context.Context, ids []entity.ContainerRegistryID) ([]entity.ContainerRegistryID, error) {
	var changed []entity.ContainerRegistryID
	woken := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("lock the purging container registries: %w", err)
		}
		for _, id := range locked {
			requested, err := s.q.RequestNamespacesPurge(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("request the purge of the namespaces of the container registry %s: %w", id, err)
			}
			for _, t := range requested {
				if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
					Target: t.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredPurged,
				}); err != nil {
					return err
				}
			}
			if len(requested) > 0 {
				changed = append(changed, id)
				woken = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if woken {
		s.wake.Notify(entity.ContainerRegistryNamespaceKind{}.Type())
	}
	return changed, nil
}
