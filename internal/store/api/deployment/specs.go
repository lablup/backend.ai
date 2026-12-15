package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields a user edits. A deployment whose termination
// is requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.DeploymentID
	in deployment.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[deployment.Deployment], error) {
	cur, found, err := db.Optional(u.q.LockDeployment(ctx, tx, u.id))
	if err != nil {
		return row.Updated[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if !found || deployment.DesiredState(cur.DesiredState) == deployment.DesiredTerminated {
		return row.Updated[deployment.Deployment]{}, nil
	}
	p := u.params(cur)
	if _, changed := u.in.Strategy.Get(); changed || !u.in.StrategySettings.IsOmitted() {
		if err := deployment.CheckStrategy(effectiveStrategy(u.in, cur), effectiveSettings(u.in, cur)); err != nil {
			return row.Updated[deployment.Deployment]{}, err
		}
	}
	r, found, err := db.Optional(u.q.UpdateDeployment(ctx, tx, p))
	if err != nil {
		return row.Updated[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[deployment.Deployment]{}, nil
	}
	return row.Updated[deployment.Deployment]{Value: toDeployment(sqlgen.GetDeploymentRow(r)), Change: row.Changed}, nil
}

func effectiveStrategy(in deployment.UpdateInput, cur sqlgen.LockDeploymentRow) string {
	if s, ok := in.Strategy.Get(); ok {
		return s
	}
	return cur.Strategy
}

func effectiveSettings(in deployment.UpdateInput, cur sqlgen.LockDeploymentRow) []byte {
	if s, ok := in.StrategySettings.Get(); ok {
		return s
	}
	if _, ok := in.Strategy.Get(); ok {
		return nil
	}
	return cur.StrategySettings
}

// params builds the statement arguments. A change of the strategy with no settings resets
// the settings to the defaults of the new strategy.
func (u updateSpec) params(cur sqlgen.LockDeploymentRow) sqlgen.UpdateDeploymentParams {
	in := u.in
	p := sqlgen.UpdateDeploymentParams{ID: u.id}
	if v, ok := in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.Tags.Get(); ok {
		if v == nil {
			v = []string{}
		}
		p.Tags = v
	}
	if v, ok := in.OpenToPublic.Get(); ok {
		p.OpenToPublic = pgtype.Bool{Bool: v, Valid: true}
	}
	if v, ok := in.ReplicaCount.Get(); ok {
		p.ReplicaCount = pgtype.Int4{Int32: v, Valid: true}
	}
	if v, ok := in.Strategy.Get(); ok {
		p.Strategy = pgtype.Text{String: v, Valid: true}
	}
	if settings := effectiveSettings(in, cur); !in.StrategySettings.IsOmitted() || !in.Strategy.IsOmitted() {
		if len(settings) == 0 {
			settings = []byte("{}")
		}
		p.StrategySettings = settings
	}
	if v, ok := in.RevisionHistoryLimit.Get(); ok {
		p.RevisionHistoryLimit = pgtype.Int4{Int32: v, Valid: true}
	}
	if v, ok := in.DeployingTimeoutSecs.Get(); ok {
		p.DeployingTimeoutSeconds = pgtype.Int4{Int32: v, Valid: true}
	}
	if v, ok := in.AgentSelectionPolicy.Get(); ok {
		p.AgentSelectionPolicy = pgtype.Text{String: string(v), Valid: true}
	}
	return p
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notTerminating{q: u.q, id: u.id}}
}

// notTerminating holds for a deployment whose termination is not requested, and for a row
// that does not exist.
type notTerminating struct {
	q  *sqlgen.Queries
	id entity.DeploymentID
}

func (g notTerminating) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetDeployment(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	return !found || deployment.DesiredState(cur.DesiredState) != deployment.DesiredTerminated, nil
}

func (notTerminating) Err() error { return deployment.CheckUpdatable(deployment.DesiredTerminated) }
