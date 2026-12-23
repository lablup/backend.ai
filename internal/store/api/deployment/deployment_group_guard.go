package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// What the API of a component and of its access tokens refuses while a deployment group holds
// them (BEP-1104).

// inDeploymentGroup is the conflict of a request that ends the deployment of a component of a
// group that is not terminated.
type inDeploymentGroup struct {
	s  *Store
	id entity.DeploymentID
	op errcode.Operation
}

func (c inDeploymentGroup) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	found, err := c.s.q.DeploymentInDeploymentGroup(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), c.op)
	}
	return found, nil
}

func (c inDeploymentGroup) Err() error {
	return deployment.Conflict(c.op, "the deployment is a component of a deployment group: remove it from the group or terminate the group")
}

// checkNotInDeploymentGroup returns the conflict of a component of a group.
func (s *Store) checkNotInDeploymentGroup(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, op errcode.Operation) error {
	c := inDeploymentGroup{s: s, id: id, op: op}
	switch found, err := c.Exists(ctx, tx); {
	case err != nil:
		return err
	case found:
		return c.Err()
	}
	return nil
}

// checkTokenNotOfDeploymentGroup returns the conflict of the purge of an access token a group
// issued.
func (s *Store) checkTokenNotOfDeploymentGroup(ctx context.Context, tx pgx.Tx, id deployment.AccessTokenID) error {
	found, err := s.q.AccessTokenIssuedByGroup(ctx, tx, id.UUID())
	switch {
	case err != nil:
		return db.TranslateError(err, deployment.Type(), errcode.Purge)
	case found:
		return deployment.Conflict(errcode.Purge, "a deployment group issued the token: remove the component that uses it from the group")
	}
	return nil
}
