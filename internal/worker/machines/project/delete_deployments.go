package projectmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const deleteDeploymentsPhase = "delete_deployments"

// deleteDeployments deletes the ended deployments and deployment groups of a purging project.
type deleteDeployments struct {
	store Store
}

func (deleteDeployments) Phase() string { return deleteDeploymentsPhase }

func (deleteDeployments) State() lifecycle.State { return lifecycle.StatePurging }

func (a deleteDeployments) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.DeleteDeploymentsCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return unskipped(ids, skip, limit), nil
}

// Apply returns Applied for a project where anything changed and Stale for any other.
func (a deleteDeployments) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	changed, err := a.store.DeleteDeployments(ctx, ids)
	if err != nil {
		return nil, err
	}
	return applied(rows, changed), nil
}
