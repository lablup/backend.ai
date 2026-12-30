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
	q     *sqlgen.Queries
	store *Store
	id    entity.DeploymentID
	in    deployment.UpdateInput
	// woke, when set, is set to true when the update changes a value the worker reads. The
	// values are compared in the transaction of the update, with the row it locked. An item of
	// a bulk update that is rolled back later can still set it: the worker wakes once more.
	woke *bool
	// model is set for the update of the model deployment, which changes the fields an update
	// of an owned deployment through the deployment API may not.
	model bool
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[deployment.Deployment], error) {
	cur, found, err := db.Optional(u.q.LockDeployment(ctx, tx, u.id))
	if err != nil {
		return row.Updated[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if !found || deployment.DesiredState(cur.DesiredState) == deployment.DesiredTerminated {
		return row.Updated[deployment.Deployment]{}, nil
	}
	if cur.ManagedBy.Valid && !u.model {
		if err := deployment.CheckOwnedUpdate(u.in); err != nil {
			return row.Updated[deployment.Deployment]{}, err
		}
	}
	if u.in.ChangesStrategy() {
		strategy, settings := u.in.EffectiveStrategy(cur.Strategy, cur.StrategySettings)
		if err := deployment.CheckStrategy(errcode.Update, strategy, settings); err != nil {
			return row.Updated[deployment.Deployment]{}, err
		}
	}
	change, err := u.routeChange(ctx, tx)
	if err != nil {
		return row.Updated[deployment.Deployment]{}, err
	}
	if err := u.checkRoute(ctx, tx, cur, change.after); err != nil {
		return row.Updated[deployment.Deployment]{}, err
	}
	p := u.params()
	id, found, err := db.Optional(u.q.UpdateDeployment(ctx, tx, p))
	if err != nil {
		return row.Updated[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[deployment.Deployment]{}, nil
	}
	got, err := u.q.GetDeployment(ctx, tx, id)
	if err != nil {
		return row.Updated[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	after := toDeployment(got)
	if err := u.followRoute(ctx, tx, cur, change); err != nil {
		return row.Updated[deployment.Deployment]{}, err
	}
	if u.woke != nil {
		// The route is compared as the frontends say it, not as the columns of the rows do.
		before, next := toDeployment(sqlgen.GetDeploymentRow(cur)), after
		before.OpenToPublic, before.RoutePort = change.before.open, change.before.port
		next.OpenToPublic, next.RoutePort = change.after.open, change.after.port
		if deployment.WorkerFieldsDiffer(before, next) {
			*u.woke = true
		}
	}
	shown, err := u.store.published(ctx, tx, errcode.Update, after)
	if err != nil {
		return row.Updated[deployment.Deployment]{}, err
	}
	return row.Updated[deployment.Deployment]{Value: shown, Change: row.Changed}, nil
}

// routeChange is the route of the deployment as it is read and as the update asks it to be. It
// is empty for an update that asks neither the public setting nor the port.
func (u updateSpec) routeChange(ctx context.Context, tx pgx.Tx) (routeChange, error) {
	if u.in.OpenToPublic.IsOmitted() && u.in.RoutePort.IsOmitted() {
		return routeChange{}, nil
	}
	before, err := u.store.publishedRoute(ctx, tx, errcode.Update, u.id)
	if err != nil {
		return routeChange{}, err
	}
	after := before
	if v, ok := u.in.OpenToPublic.Get(); ok {
		after.open = v
	}
	if v, ok := u.in.RoutePort.Get(); ok {
		after.port = &v
	} else if u.in.RoutePort.IsNull() {
		after.port = nil
	}
	return routeChange{before: before, after: after}, nil
}

// checkRoute refuses a request to open the deployment or to choose a port that an active
// revision cannot take. next is the route the update asks for.
func (u updateSpec) checkRoute(ctx context.Context, tx pgx.Tx, cur sqlgen.LockDeploymentRow, next routeOf) error {
	var asked deployment.RouteSettings
	asked.OpenToPublic, _ = u.in.OpenToPublic.Get()
	if v, ok := u.in.RoutePort.Get(); ok {
		asked.Port = &v
	}
	if !asked.OpenToPublic && asked.Port == nil {
		return nil
	}
	serving, err := u.store.revisionPorts(ctx, tx, errcode.Update, cur.CurrentRevisionID, cur.TargetRevisionID)
	if err != nil {
		return err
	}
	if err := deployment.CheckRouteRequest(errcode.Update, asked, serving); err != nil {
		return err
	}
	return deployment.CheckRouteProtocol(errcode.Update, deployment.RouteSettings{OpenToPublic: next.open, Port: next.port}, serving)
}

// followRoute makes the ingress frontend follow the public setting and the port the update
// changes.
func (u updateSpec) followRoute(ctx context.Context, tx pgx.Tx, cur sqlgen.LockDeploymentRow, c routeChange) error {
	if c.before.open == c.after.open && equalPorts(c.before.port, c.after.port) {
		return nil
	}
	serving, err := u.store.revisionPorts(ctx, tx, errcode.Update, cur.CurrentRevisionID, cur.TargetRevisionID)
	if err != nil {
		return err
	}
	c.serving = serving
	return u.store.updateFrontend(ctx, tx, c)
}

// params builds the statement arguments.
func (u updateSpec) params() sqlgen.UpdateDeploymentParams {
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
	if v, ok := in.RoutePort.Get(); ok {
		p.RoutePort = int4(v)
	}
	p.ClearRoutePort = in.RoutePort.IsNull()
	if v, ok := in.ReplicaCount.Get(); ok {
		p.ReplicaCount = pgtype.Int4{Int32: v, Valid: true}
	}
	if v, ok := in.Strategy.Get(); ok {
		p.Strategy = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.StrategySettings.Get(); ok {
		p.StrategySettings = v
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
