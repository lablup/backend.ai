package workerrevisionports

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	values, err := s.q.ListPresetValues(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the preset values of the revisions with no port: %w", err)
	}
	valuesOf := map[uuid.UUID][]deployment.PresetValue{}
	for _, v := range values {
		valuesOf[v.DeploymentRevisionID.UUID] = append(valuesOf[v.DeploymentRevisionID.UUID], deployment.PresetValue{
			RuntimeVariantPresetID: v.RuntimeVariantPresetID, PresetTarget: v.PresetTarget, ValueType: v.ValueType, Key: v.Key, Value: v.Value})
	}
	out := make([]deployment.PortlessRevision, len(rows))
	for i, r := range rows {
		out[i] = deployment.PortlessRevision{
			ID: entity.NewFieldID[deployment.RevisionKind](r.ID), Stored: r.ModelDefinition, Override: r.ModelDefinitionOverride,
			Default: r.DefaultModelDefinition, ReadsFiles: r.ReadsVfolderConfigFiles,
			Folder: deployment.ModelFolder{
				VolumeName: r.VolumeName, QuotaScopeID: r.QuotaScopeID, RelativePath: r.RelativePath, DefinitionPath: r.ModelDefinitionPath,
			},
			ServedName: r.ServedName, DeploymentName: r.DeploymentName, VariantName: r.VariantName,
			Environ: r.Environ, Destination: r.ModelMountDestination, Values: valuesOf[r.ID],
		}
		if r.StartupCommand.Valid {
			out[i].Startup = &r.StartupCommand.String
		}
		if r.BootstrapScript.Valid {
			out[i].Bootstrap = &r.BootstrapScript.String
		}
		if r.MetricsPort.Valid {
			out[i].Metrics = &deployment.MetricsEndpoint{Port: r.MetricsPort.Int32, Path: r.MetricsPath.String}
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
	if err := s.setCommand(ctx, tx, id, serving.Model); err != nil {
		return false, err
	}
	return true, s.q.MarkRouteChanged(ctx, tx, owners[0])
}

// setCommand writes what the revision runs and moves the mount of its model folder to where the
// definition reads it. A nil model writes nothing.
func (s *Store) setCommand(ctx context.Context, tx pgx.Tx, id uuid.UUID, model *deployment.ModelServing) error {
	if model == nil {
		return nil
	}
	params := sqlgen.SetCommandParams{ID: id, StartupCommand: text(model.Startup), BootstrapScript: text(model.Bootstrap), Environ: model.Environ}
	if m := model.Metrics; m != nil {
		params.MetricsPort = pgtype.Int4{Int32: m.Port, Valid: true}
		params.MetricsPath = pgtype.Text{String: m.Path, Valid: true}
	}
	if err := s.q.SetCommand(ctx, tx, params); err != nil {
		return err
	}
	return s.q.SetModelMountDestination(ctx, tx, sqlgen.SetModelMountDestinationParams{ID: id, Destination: model.Destination})
}

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}
