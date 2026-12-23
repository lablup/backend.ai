package workervolumeusage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/volumeusage/internal/sqlgen"
)

// Store records the computations and the usages of the storage volumes. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	objects *runtimeobject.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker volume usage store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), objects: runtimeobject.New()}, nil
}

// Targets returns one ready volume of each of names that has one, in the order of the names.
func (s *Store) Targets(ctx context.Context, names []string) ([]storagevolume.UsageTarget, error) {
	rows, err := s.q.ListUsageTargets(ctx, s.pool, names)
	if err != nil {
		return nil, fmt.Errorf("find the volumes of the usage: %w", err)
	}
	out := make([]storagevolume.UsageTarget, 0, len(rows))
	for _, r := range rows {
		out = append(out, storagevolume.UsageTarget{ID: r.ID, Name: r.Name, OperationID: r.OperationID})
	}
	return out, nil
}

// Begin records operationID as the computation of the volume. It reports false, and writes
// nothing, when the volume has a computation that has not ended or is not ready.
func (s *Store) Begin(ctx context.Context, volume entity.StorageVolumeID, operationID string) (bool, error) {
	begun := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := s.q.BeginUsageOperation(ctx, tx, sqlgen.BeginUsageOperationParams{ID: volume, OperationID: operationID})
		if err != nil || n == 0 {
			return err
		}
		begun = true
		_, err = s.objects.Register(ctx, tx, objectKey(operationID), volume.Runtime())
		return err
	})
	if err != nil {
		return false, fmt.Errorf("record the usage computation %s: %w", operationID, err)
	}
	return begun, nil
}

// End forgets the computation operationID of the volume.
func (s *Store) End(ctx context.Context, volume entity.StorageVolumeID, operationID string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.end(ctx, tx, sqlgen.EndUsageOperationParams{ID: volume, OperationID: operationID})
	})
	if err != nil {
		return fmt.Errorf("end the usage computation %s: %w", operationID, err)
	}
	return nil
}

func (s *Store) end(ctx context.Context, tx pgx.Tx, p sqlgen.EndUsageOperationParams) error {
	n, err := s.q.EndUsageOperation(ctx, tx, p)
	if err != nil || n == 0 {
		return err
	}
	return s.objects.Delete(ctx, tx, objectKey(p.OperationID))
}

// Save stores the usages computed by the computation of target and ends it. It reports false, and
// stores no usage, when the computation is not the recorded one or the usages are not newer than
// the stored ones.
func (s *Store) Save(ctx context.Context, target storagevolume.UsageTarget, usages storagevolume.ScopeUsages) (bool, error) {
	written := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		stored, err := s.q.LockUsageOperation(ctx, tx, sqlgen.LockUsageOperationParams{ID: target.ID, OperationID: target.OperationID})
		if err != nil || len(stored) == 0 {
			return err
		}
		if !stored[0].Valid || usages.ComputedAt.After(stored[0].Time) {
			if err := s.write(ctx, tx, target.ID, usages); err != nil {
				return err
			}
			written = true
		}
		return s.end(ctx, tx, sqlgen.EndUsageOperationParams{ID: target.ID, OperationID: target.OperationID})
	})
	if err != nil {
		return false, fmt.Errorf("store the usages of the volume %s: %w", target.Name, err)
	}
	return written, nil
}

func (s *Store) write(ctx context.Context, tx pgx.Tx, volume entity.StorageVolumeID, usages storagevolume.ScopeUsages) error {
	// A nil array would match no row, so an empty set of scopes is an empty array.
	scopes := slices.AppendSeq(make([]string, 0, len(usages.Bytes)), maps.Keys(usages.Bytes))
	if err := s.q.DeleteGoneUsages(ctx, tx, sqlgen.DeleteGoneUsagesParams{StorageVolumeID: volume, QuotaScopeIds: scopes}); err != nil {
		return err
	}
	if len(scopes) > 0 {
		encoded, err := json.Marshal(usages.Bytes)
		if err != nil {
			return fmt.Errorf("encode the usages: %w", err)
		}
		if err := s.q.UpsertUsages(ctx, tx, sqlgen.UpsertUsagesParams{StorageVolumeID: volume.UUID(), Usages: encoded}); err != nil {
			return err
		}
	}
	return s.q.SetUsageComputedAt(ctx, tx, sqlgen.SetUsageComputedAtParams{ID: volume, ComputedAt: pgtype.Timestamptz{Time: usages.ComputedAt, Valid: true}})
}

func objectKey(operationID string) runtimeobject.ObjectKey {
	return runtimeobject.ObjectKey{Kind: vfolder.ObjectKind, ID: operationID}
}
