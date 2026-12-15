package deploymentstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// Get returns a deployment whatever its state is, read from the primary (BEP-1094: a single
// get reads the primary). A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each deployment of ids. A deployment the acting user cannot read or that does
// not exist is in Failed and does not undo the others. It reads from the primary and records
// no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []entity.DeploymentID) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. A deployment whose
// termination is requested is a conflict, and changing replica_count clears
// desired_replica_count.
func (s *Store) Update(ctx context.Context, id entity.DeploymentID, in deployment.UpdateInput) (deployment.Deployment, error) {
	return standard.Update(ctx, s.std, s.rows, deployment.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each deployment of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []deployment.UpdateItem) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// GlobalSearch searches the deployments of the whole table (a superadmin or a monitor). It
// is not a standard.GlobalSearch call because it fills the current revision of each
// deployment of the page, a column of another table; switch to standard when
// standard.Filler is available. It reads from the standby when the standby replayed the
// write positions of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return pipeline.Read(ctx, s.std.Pipeline, globalSearch{s: s, in: in})
}
