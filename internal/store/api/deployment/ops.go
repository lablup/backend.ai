package deploymentstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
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
// desired_replica_count. After the commit of a change of a field the worker reads it wakes
// the worker.
func (s *Store) Update(ctx context.Context, id entity.DeploymentID, in deployment.UpdateInput) (deployment.Deployment, error) {
	d, err := standard.Update(ctx, s.std, s.rows, deployment.UpdateItem{ID: id, Input: in})
	if err != nil {
		return d, err
	}
	if in.WakesWorker() {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return d, nil
}

// PartialBulkUpdate updates each deployment of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []deployment.UpdateItem) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	if err != nil {
		return res, err
	}
	inputs := make(map[entity.DeploymentID]deployment.UpdateInput, len(items))
	for _, it := range items {
		inputs[it.ID] = it.Input
	}
	for _, d := range res.Successes {
		if inputs[d.ID].WakesWorker() {
			s.std.Wakeup.Notify(deployment.Type())
			break
		}
	}
	return res, nil
}

// GlobalSearch searches the deployments of the whole table (a superadmin or a monitor). It
// reads from the standby when the standby replayed the write positions of the request
// (BEP-1094) and fills the current revision of each deployment of the page. A read records no
// audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}
