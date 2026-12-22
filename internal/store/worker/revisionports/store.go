package workerrevisionports

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/revisionports/internal/sqlgen"
)

// Store reads and fills the revisions. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker revision ports store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// Portless returns at most limit model revisions with no port whose id is after after.
func (s *Store) Portless(ctx context.Context, after deployment.RevisionID, limit int) ([]deployment.PortlessRevision, error) {
	rows, err := s.q.ListPortlessRevisions(ctx, s.pool, sqlgen.ListPortlessRevisionsParams{After: after.UUID(), Lim: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the revisions with no port: %w", err)
	}
	out := make([]deployment.PortlessRevision, len(rows))
	for i, r := range rows {
		out[i] = deployment.PortlessRevision{
			ID: entity.NewFieldID[deployment.RevisionKind](r.ID), Stored: r.ModelDefinition, Override: r.ModelDefinitionOverride,
			Default: r.DefaultModelDefinition, ReadsFiles: r.ReadsVfolderConfigFiles,
			Folder: deployment.ModelFolder{
				VolumeName: r.VolumeName, QuotaScopeID: r.QuotaScopeID, RelativePath: r.RelativePath, DefinitionPath: r.ModelDefinitionPath,
			},
		}
		if r.ModelVfolderID != nil {
			out[i].Folder.VFolderID = *r.ModelVfolderID
		}
	}
	return out, nil
}

// Fill writes what a model definition says the revision serves. It reports whether it wrote.
func (s *Store) Fill(ctx context.Context, id deployment.RevisionID, serving deployment.Serving) (bool, error) {
	filled := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		filled, err = s.fill(ctx, tx, id.UUID(), serving)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("fill the ports of the revision %s: %w", id.UUID(), err)
	}
	return filled, nil
}

func (s *Store) fill(ctx context.Context, tx pgx.Tx, id uuid.UUID, serving deployment.Serving) (bool, error) {
	// No row is a revision that was removed after it was listed.
	owners, err := s.q.LockDeploymentOfRevision(ctx, tx, id)
	if err != nil || len(owners) == 0 {
		return false, err
	}
	locked, err := s.q.LockRevision(ctx, tx, id)
	if err != nil || len(locked) == 0 {
		return false, err
	}
	// Read after the lock, so the ports another server wrote while this one waited are seen.
	has, err := s.q.RevisionHasPorts(ctx, tx, id)
	if err != nil || has {
		return false, err
	}
	for i, p := range serving.Ports {
		if err := s.q.InsertPort(ctx, tx, sqlgen.InsertPortParams{RevisionID: id, Position: int32(i), Port: p.Port, Protocol: string(p.Protocol)}); err != nil {
			return false, err
		}
	}
	if h := serving.HealthCheck; h != nil {
		if err := s.q.SetHealthCheck(ctx, tx, sqlgen.SetHealthCheckParams{
			ID: id, HealthCheckPort: h.Port, HealthCheckPath: h.Path, HealthCheckInterval: h.Interval,
			HealthCheckMaxRetries: h.MaxRetries, HealthCheckInitialDelay: h.InitialDelay,
			HealthCheckMaxWaitTime: h.MaxWaitTime, HealthCheckExpectedStatusCode: h.ExpectedStatusCode,
		}); err != nil {
			return false, err
		}
	}
	return true, s.q.MarkRouteChanged(ctx, tx, owners[0])
}
