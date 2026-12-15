package workerimage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/image/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one image.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store runs the purge of the images. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker image store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New()}, nil
}

// Current returns the rows of the images of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.ImageID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the images: %w", err)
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

// BeginPurgeCandidates returns at most limit deleted images whose purge is requested and
// whose last failure row of the phase begin_purge, after the last state change of the image,
// is not within the backoff of base, at most maximum.
func (s *Store) BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ImageID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the images to begin the purge of: %w", err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging images whose last failure row of the phase
// purge, after the last state change of the image, is not within the backoff of base, at most
// maximum.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ImageID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the images to purge: %w", err)
	}
	return ids, nil
}

// BeginPurge moves the deleted images of ids whose purge is requested to purging, records the
// moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, ids []entity.ImageID) ([]entity.ImageID, error) {
	var moved []entity.ImageID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the images: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateDeleted, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging images of ids, with their permission graph nodes, and records the
// deletions.
func (s *Store) Purge(ctx context.Context, ids []entity.ImageID) (image.PurgeResult, error) {
	var res image.PurgeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return image.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.ImageID) (image.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return image.PurgeResult{}, fmt.Errorf("lock the purging images: %w", err)
	}
	var purged []entity.ImageID
	for _, id := range locked {
		ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, id: id})
		if err != nil {
			return image.PurgeResult{}, err
		}
		if ok {
			purged = append(purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(purged, lifecycle.StatePurging, to)}); err != nil {
		return image.PurgeResult{}, err
	}
	return image.PurgeResult{Purged: purged}, nil
}

func changes(ids []entity.ImageID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

func uuids(ids []entity.ImageID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// purger deletes one locked image for row.Purge. It has no guard and no conflict: Purge
// passes only the images it locked in purging.
type purger struct {
	q  *sqlgen.Queries
	id entity.ImageID
}

func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteImage(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the image %s: %w", p.id, err)
	}
	return n == 1, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }
