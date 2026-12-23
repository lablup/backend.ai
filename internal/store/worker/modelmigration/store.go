package workermodelmigration

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/modelmigration"
)

// Store lists and migrates the model deployments. Build it with New.
type Store struct {
	pool     *pgxpool.Pool
	migrator *modelmigration.Migrator
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker model migration store: pool is required")
	}
	return &Store{pool: pool, migrator: modelmigration.New(graph.New())}, nil
}

// Unmigrated returns at most limit deployments to migrate whose id is after after.
func (s *Store) Unmigrated(ctx context.Context, after entity.DeploymentID, limit int) ([]entity.DeploymentID, error) {
	return s.migrator.Unmigrated(ctx, s.pool, after, limit)
}

// Migrate migrates the deployment. It reports whether it did.
func (s *Store) Migrate(ctx context.Context, id entity.DeploymentID) (bool, error) {
	done := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		done, err = s.migrator.Migrate(ctx, tx, entity.NewID[modeldeployment.Kind](id.UUID()).Runtime())
		return err
	})
	if err != nil {
		return false, fmt.Errorf("migrate the model deployment %s: %w", id.UUID(), err)
	}
	return done, nil
}
