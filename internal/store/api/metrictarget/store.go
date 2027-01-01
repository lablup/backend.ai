package metrictargetstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metrictarget"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/metrictarget/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
}

// Store reads the targets. Build it with New.
type Store struct {
	env pipeline.Env
	q   *sqlgen.Queries
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("metric target store: Pools is required")
	case d.Pipeline.Gate == nil:
		// pipeline.ReadPublic reads the public singleton of the gate.
		return nil, errors.New("metric target store: Gate is required")
	}
	return &Store{env: d.Pipeline, q: sqlgen.New()}, nil
}

// ListAgentTargets returns the bare-metal agents not observed terminated, in the order of the ids.
func (s *Store) ListAgentTargets(ctx context.Context) ([]metrictarget.Agent, error) {
	return pipeline.ReadPublic(ctx, s.env, agentsRead{q: s.q})
}

// ListKernelTargets returns every running kernel on a bare-metal agent in the order of the ids.
func (s *Store) ListKernelTargets(ctx context.Context) ([]metrictarget.Kernel, error) {
	return pipeline.ReadPublic(ctx, s.env, kernelsRead{q: s.q})
}

type agentsRead struct{ q *sqlgen.Queries }

func (agentsRead) Operation() rbac.Operation { return metrictarget.ListAgentsOperation() }

func (agentsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r agentsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]metrictarget.Agent, error) {
	rows, err := r.q.ListMetricTargetAgents(ctx, tx)
	if err != nil {
		return nil, db.TranslateError(err, entity.AgentKind{}.Type(), errcode.Search)
	}
	out := make([]metrictarget.Agent, len(rows))
	for i, row := range rows {
		out[i] = metrictarget.Agent{
			ID: row.ID, ResourceGroupID: row.ResourceGroupID, Addr: row.Addr,
			DataSource: dataSource(row.DataSourceID, row.DataSourceName),
		}
	}
	return out, nil
}

type kernelsRead struct{ q *sqlgen.Queries }

func (kernelsRead) Operation() rbac.Operation { return metrictarget.ListKernelsOperation() }

func (kernelsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r kernelsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]metrictarget.Kernel, error) {
	rows, err := r.q.ListMetricTargetKernels(ctx, tx)
	if err != nil {
		return nil, db.TranslateError(err, entity.SessionKind{}.Type(), errcode.Search)
	}
	out := make([]metrictarget.Kernel, len(rows))
	for i, row := range rows {
		out[i] = metrictarget.Kernel{
			Agent: metrictarget.Agent{
				ID: row.AgentID, ResourceGroupID: row.ResourceGroupID, Addr: row.Addr,
				DataSource: dataSource(row.DataSourceID, row.DataSourceName),
			},
			DomainID: row.DomainID, ProjectID: row.ProjectID, UserID: row.UserID,
			SessionID: row.SessionID, KernelID: entity.NewFieldID[entity.KernelKind](row.KernelID),
		}
		if row.DeploymentID != uuid.Nil {
			id := entity.NewID[entity.DeploymentKind](row.DeploymentID)
			out[i].DeploymentID = &id
		}
	}
	return out, nil
}

// dataSource is nil for the nil id, which the queries answer when there is no data source.
func dataSource(id uuid.UUID, name string) *metrictarget.DataSource {
	if id == uuid.Nil {
		return nil
	}
	return &metrictarget.DataSource{ID: entity.NewID[datasourceentity.Kind](id), Name: name}
}
