package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// bulkGetDeployments is BulkGet with the rows read together, so a list that names a deployment on each
// item (the model deployments) reads them in the same number of statements whatever its size.
func (s *Store) bulkGetDeployments(ctx context.Context, ids []entity.DeploymentID) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	if err := s.rows.ValidateIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.DeploymentID, deployment.Deployment]{}, err
	}
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &deploymentBulkGet{s: s, ids: ids})
}

type deploymentBulkGet struct {
	s   *Store
	ids []entity.DeploymentID
	// got is nil until the first item is read.
	got map[entity.DeploymentID]deployment.Deployment
}

func (*deploymentBulkGet) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: deployment.BulkGetOperation(), Kind: rbac.BulkEntities}
}

func (*deploymentBulkGet) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (b *deploymentBulkGet) Items() []entity.DeploymentID { return b.ids }

func (*deploymentBulkGet) Targets(id entity.DeploymentID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (b *deploymentBulkGet) Read(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (deployment.Deployment, error) {
	if b.got == nil {
		got, err := b.load(ctx, tx)
		if err != nil {
			return deployment.Deployment{}, err
		}
		b.got = got
	}
	d, ok := b.got[id]
	if !ok {
		return deployment.Deployment{}, deployment.NotFound(errcode.Read)
	}
	return d, nil
}

func (b *deploymentBulkGet) load(ctx context.Context, tx pgx.Tx) (map[entity.DeploymentID]deployment.Deployment, error) {
	n := len(b.ids)
	q := search.Query{Where: search.In(schema.DeploymentsID, b.ids), Page: query.Page{Limit: &n}, Columns: searchColumns(), Skip: query.Skip{Total: true}}
	res, err := b.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if len(res.Items) > 0 {
		if err := b.s.rows.Fill(ctx, tx, res.Items); err != nil {
			return nil, err
		}
	}
	out := make(map[entity.DeploymentID]deployment.Deployment, len(res.Items))
	for _, d := range res.Items {
		out[d.ID] = d
	}
	return out, nil
}
