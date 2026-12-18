package networkstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/store/api/network/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
)

// The value of projects.state a create reads.
const projectStateReady = "ready"

// createSpec is the row.EntityCreator of a network: the row in the state creating, its runtime
// object and its node, created in the project. Record writes the first state with the creator
// as the actor.
type createSpec struct {
	s  *Store
	in network.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (network.Network, error) {
	if err := c.checkProject(ctx, tx); err != nil {
		return network.Network{}, err
	}
	driver, err := c.driver(ctx, tx)
	if err != nil {
		return network.Network{}, err
	}
	created, err := c.s.q.CreateNetwork(ctx, tx, sqlgen.CreateNetworkParams{Name: c.in.Name, Driver: driver, AllowedScope: string(c.in.Scope()), ProjectID: c.in.ProjectID})
	if err != nil {
		return network.Network{}, db.TranslateError(err, network.Type(), errcode.Create)
	}
	n := toNetwork(networkRow(created))
	key := runtimeobject.ObjectKey{Kind: network.ObjectKind, ID: n.ID.UUID().String()}
	if _, err := c.s.objects.Register(ctx, tx, key, n.ID.Runtime()); err != nil {
		return network.Network{}, err
	}
	return n, nil
}

// driver reads the default network driver of the resource group the network is created with.
func (c createSpec) driver(ctx context.Context, tx pgx.Tx) (string, error) {
	p := sqlgen.NetworkDriverOfProjectParams{ProjectID: c.in.ProjectID}
	if c.in.ResourceGroupID != nil {
		p.ResourceGroupID = uuid.NullUUID{UUID: c.in.ResourceGroupID.UUID(), Valid: true}
	}
	driver, found, err := db.Optional(c.s.q.NetworkDriverOfProject(ctx, tx, p))
	switch {
	case err != nil:
		return "", db.TranslateError(err, network.Type(), errcode.Create)
	case !found && c.in.ResourceGroupID != nil:
		return "", network.ErrResourceGroupNotUsable()
	case !found || !driver.Valid || driver.String == "":
		return "", network.ErrNoDriver()
	}
	return driver.String, nil
}

// checkProject holds the project row until the end of the transaction, so the creates of one
// project count one after the other, and refuses a project that is not ready or has the most
// networks its resource policy allows.
func (c createSpec) checkProject(ctx context.Context, tx pgx.Tx) error {
	proj, found, err := db.Optional(c.s.q.LockProjectForNetwork(ctx, tx, c.in.ProjectID))
	switch {
	case err != nil:
		return db.TranslateError(err, network.Type(), errcode.Create)
	case !found:
		return network.ErrProjectNotFound()
	case proj.State != projectStateReady:
		return network.ErrProjectNotReady()
	case !proj.MaxNetworkCount.Valid:
		return nil
	}
	count, err := c.s.q.CountNetworksOfProject(ctx, tx, c.in.ProjectID)
	switch {
	case err != nil:
		return db.TranslateError(err, network.Type(), errcode.Create)
	case count >= proj.MaxNetworkCount.Int32:
		return network.ErrCountLimit()
	}
	return nil
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, n network.Network) error {
	return c.s.history.RecordState(ctx, tx, history.StateChange{Target: n.ID.Runtime(), To: lifecycle.State(n.State)})
}

func (createSpec) Target(n network.Network) entity.RuntimeID { return n.ID.Runtime() }

func (c createSpec) CreatedIn(network.Network) []entity.RuntimeID {
	return []entity.RuntimeID{c.in.ProjectID.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the name and the allowed scope. A network whose purge is requested, and the network
// of a session, are not updated: the statement skips them and the guards name the conflict.
type updateSpec struct {
	s  *Store
	id entity.NetworkID
	in network.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[network.Network], error) {
	p := sqlgen.UpdateNetworkParams{ID: u.id}
	if u.in.Name != nil {
		p.Name = pgtype.Text{String: *u.in.Name, Valid: true}
	}
	if u.in.AllowedScope != nil {
		p.AllowedScope = pgtype.Text{String: string(*u.in.AllowedScope), Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateNetwork(ctx, tx, p))
	if err != nil {
		return row.Updated[network.Network]{}, db.TranslateError(err, network.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[network.Network]{}, nil
	}
	n := toNetwork(networkRow(r))
	return row.Updated[network.Network]{Value: n, Change: row.Changed}, nil
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notOwned{s: u.s, id: u.id, op: errcode.Update}, notRequested{s: u.s, id: u.id, op: errcode.Update}}
}

// notOwned holds for a network no session owns, and for a row that does not exist.
type notOwned struct {
	s  *Store
	id entity.NetworkID
	op errcode.Operation
}

func (g notOwned) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	owned, err := g.s.q.IsOwnedNetwork(ctx, tx, g.id)
	if err != nil {
		return false, db.TranslateError(err, network.Type(), g.op)
	}
	return !owned, nil
}

func (g notOwned) Err() error { return network.ErrOwned(g.op) }

// notRequested holds for a network whose purge is not requested, and for a row that does not
// exist.
type notRequested struct {
	s  *Store
	id entity.NetworkID
	op errcode.Operation
}

func (g notRequested) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.s.q.GetNetwork(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, network.Type(), g.op)
	}
	return !found || network.DesiredState(cur.DesiredState) == network.NoRequest, nil
}

func (g notRequested) Err() error { return network.CheckUpdatable(network.DesiredPurged) }

// purgeSpec is the row.PurgeRequester of a network: it sets desired_state to purged from any
// state. A network whose purge is requested is returned as it is, Unchanged.
type purgeSpec struct {
	s  *Store
	id entity.NetworkID
}

func (p purgeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[network.Network], error) {
	// The row lock serializes the requests of one network: the statement below sees what the
	// request that held the lock left.
	cur, found, err := db.Optional(p.s.q.LockNetwork(ctx, tx, p.id))
	if err != nil {
		return row.Updated[network.Network]{}, db.TranslateError(err, network.Type(), errcode.Purge)
	}
	if !found {
		return row.Updated[network.Network]{}, nil
	}
	if n := toNetwork(networkRow(cur)); n.DesiredState != network.NoRequest {
		return row.Updated[network.Network]{Value: n, Change: row.Unchanged}, nil
	}
	owned, err := p.s.q.IsOwnedNetwork(ctx, tx, p.id)
	if err != nil {
		return row.Updated[network.Network]{}, db.TranslateError(err, network.Type(), errcode.Purge)
	}
	if owned {
		return row.Updated[network.Network]{}, network.ErrOwned(errcode.Purge)
	}
	r, err := p.s.q.RequestPurgeNetwork(ctx, tx, p.id)
	if err != nil {
		return row.Updated[network.Network]{}, db.TranslateError(err, network.Type(), errcode.Purge)
	}
	return row.Updated[network.Network]{Value: toNetwork(networkRow(r)), Change: row.Changed}, nil
}

func (purgeSpec) Guards() []row.Guard { return nil }

// noSpec is the soft delete and the restore of a table that has none: the operation is not
// offered, so the update is not called, and a call answers not implemented.
type noSpec struct {
	op errcode.Operation
}

func (n noSpec) Update(context.Context, pgx.Tx) (row.Updated[network.Network], error) {
	return row.Updated[network.Network]{}, errcode.NewEntity(network.Type(), n.op, errcode.NotImplemented)
}

func (noSpec) Guards() []row.Guard { return nil }
