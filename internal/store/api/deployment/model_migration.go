package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
)

// migrateModel migrates a model deployment that is not migrated in the transaction of a write of
// the deployment API, so that the write is one of the model deployment. It reports whether it
// did. The gate decided before it, with the permissions of the deployment.
func (s *Store) migrateModel(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (bool, error) {
	return s.migrator.Migrate(ctx, tx, entity.NewID[modeldeployment.Kind](id.UUID()).Runtime())
}

// migrateAndTerminate is terminate for a request of the deployment API.
func (s *Store) migrateAndTerminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, force bool) (terminated, error) {
	if _, err := s.migrateModel(ctx, tx, id); err != nil {
		return terminated{}, err
	}
	return s.terminate(ctx, tx, id, force)
}
