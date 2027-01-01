package workerfairshare

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/fairshare/internal/sqlgen"
)

// Store records the usage of the kernels and of the replicas without a session and calculates
// the fair shares. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker fair share store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// ResourceGroups returns every resource group.
func (s *Store) ResourceGroups(ctx context.Context) ([]entity.ResourceGroupID, error) {
	ids, err := s.q.ResourceGroups(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("read the resource groups: %w", err)
	}
	return ids, nil
}

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func timestamps(ts []time.Time) []pgtype.Timestamptz {
	out := make([]pgtype.Timestamptz, 0, len(ts))
	for _, t := range ts {
		out = append(out, timestamp(t))
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

// touched is the buckets a usage insert wrote, by kind.
type touched struct {
	domains, projects, users []uuid.UUID
}

// setCapacities sets the capacity of the slot rows of the usage buckets of the resource group
// to the capacity of its agents and returns the capacity by slot name. A calculation sets every
// bucket of the group (only is nil); an observation sets the buckets it wrote (only). Both lock
// the rows by bucket and slot.
func (s *Store) setCapacities(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, only *touched) (map[string]float64, error) {
	rows, err := s.q.GroupCapacity(ctx, tx, id)
	if err != nil {
		return nil, fmt.Errorf("read the capacity of the resource group %s: %w", id, err)
	}
	capacity := make(map[string]float64, len(rows))
	types := make([]uuid.UUID, 0, len(rows))
	amounts := make([]float64, 0, len(rows))
	for _, r := range rows {
		capacity[r.SlotName] = r.Capacity
		types, amounts = append(types, r.SlotTypeID.UUID()), append(amounts, r.Capacity)
	}
	if len(rows) == 0 {
		return capacity, nil
	}
	every := only == nil
	if only == nil {
		only = &touched{}
	}
	if err := s.q.SetDomainBucketCapacities(ctx, tx, sqlgen.SetDomainBucketCapacitiesParams{
		ResourceGroupID: id, SlotTypeIds: types, Capacities: amounts, Every: every, BucketIds: only.domains,
	}); err != nil {
		return nil, fmt.Errorf("set the capacity of the domain usage buckets: %w", err)
	}
	if err := s.q.SetProjectBucketCapacities(ctx, tx, sqlgen.SetProjectBucketCapacitiesParams{
		ResourceGroupID: id, SlotTypeIds: types, Capacities: amounts, Every: every, BucketIds: only.projects,
	}); err != nil {
		return nil, fmt.Errorf("set the capacity of the project usage buckets: %w", err)
	}
	if err := s.q.SetUserBucketCapacities(ctx, tx, sqlgen.SetUserBucketCapacitiesParams{
		ResourceGroupID: id, SlotTypeIds: types, Capacities: amounts, Every: every, BucketIds: only.users,
	}); err != nil {
		return nil, fmt.Errorf("set the capacity of the user usage buckets: %w", err)
	}
	return capacity, nil
}
