package modelmigration

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/modelmigration/internal/sqlgen"
)

// Graph writes the permission graph rows of a migration; *graph.Writer implements it.
type Graph interface {
	Mirror(ctx context.Context, tx pgx.Tx, from, to entity.RuntimeID) error
	MoveShares(ctx context.Context, tx pgx.Tx, from, to entity.RuntimeID) error
}

// Migrator migrates model deployments. Build it with New.
type Migrator struct {
	graph Graph
	q     *sqlgen.Queries
}

// New returns a Migrator that writes the graph through graph.
func New(graph Graph) *Migrator { return &Migrator{graph: graph, q: sqlgen.New()} }

// Unmigrated returns at most limit deployments to migrate whose id is after after, in the order
// of their ids.
func (m *Migrator) Unmigrated(ctx context.Context, conn sqlgen.DBTX, after entity.DeploymentID, limit int) ([]entity.DeploymentID, error) {
	ids, err := m.q.ListUnmigrated(ctx, conn, sqlgen.ListUnmigratedParams{After: after.UUID(), Lim: int32(limit)})
	if err != nil {
		return nil, db.TranslateError(err, entity.DeploymentKind{}.Type(), errcode.Search)
	}
	out := make([]entity.DeploymentID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.DeploymentKind](id)
	}
	return out, nil
}

// Migrate migrates the deployment of the model deployment model in the transaction, which is
// READ COMMITTED. It locks the deployment and then its shares. It reports
// whether it did: false for a deployment that does not exist, is migrated already or names no
// model.
func (m *Migrator) Migrate(ctx context.Context, tx pgx.Tx, model entity.RuntimeID) (bool, error) {
	// Read with no lock first, so the write of a deployment that names no model takes none.
	if ok, err := m.unmigrated(ctx, tx, model.UUID); err != nil || !ok {
		return false, err
	}
	if _, err := m.q.LockDeployment(ctx, tx, model.UUID); err != nil {
		return false, failed(err, model)
	}
	// Read again after the lock: another transaction may have migrated it while this one waited.
	if ok, err := m.unmigrated(ctx, tx, model.UUID); err != nil || !ok {
		return false, err
	}
	// The graph is copied below, so no share may change it meanwhile. In READ COMMITTED a
	// statement after the lock reads what the change before it committed.
	if _, err := m.q.LockShares(ctx, tx, model.UUID); err != nil {
		return false, failed(err, model)
	}
	if err := m.write(ctx, tx, model); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Migrator) unmigrated(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	ok, err := m.q.IsUnmigrated(ctx, tx, id)
	if err != nil {
		return false, db.TranslateError(err, entity.DeploymentKind{}.Type(), errcode.Update)
	}
	return ok, nil
}

func (m *Migrator) write(ctx context.Context, tx pgx.Tx, model entity.RuntimeID) error {
	id := model.UUID
	steps := []func(context.Context, sqlgen.DBTX, uuid.UUID) error{
		m.q.InsertModelDeployment,
		m.q.InsertModelRevisions,
		m.q.InsertModelRevisionSlots,
		m.q.InsertModelRevisionMounts,
		m.q.InsertModelRevisionPresetValues,
		m.q.SetManagedByModelDeployment,
	}
	for _, step := range steps {
		if err := step(ctx, tx, id); err != nil {
			return failed(err, model)
		}
	}
	dep := entity.NewID[entity.DeploymentKind](id).Runtime()
	if err := m.graph.Mirror(ctx, tx, dep, model); err != nil {
		return err
	}
	if err := m.q.MoveShares(ctx, tx, id); err != nil {
		return failed(err, model)
	}
	return m.graph.MoveShares(ctx, tx, dep, model)
}

func failed(err error, model entity.RuntimeID) error {
	return db.TranslateError(err, model.Type, errcode.Update)
}
