package idlecheckerstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an idle checker with its permission graph node in the global scope. The gate
// is the global CREATE. The settings must match the shape of the type, a utilization checker
// needs a session metric preset, and a type that is not registered or disabled is invalid
// input. The name is not unique.
func (s *Store) Create(ctx context.Context, in idlechecker.CreateInput) (idlechecker.IdleChecker, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in idlechecker.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: idlechecker.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (idlechecker.IdleChecker, error) {
	if err := w.in.Validate(); err != nil {
		return idlechecker.IdleChecker{}, err
	}
	name, err := entityext.ParseName(w.in.Type)
	if err != nil {
		return idlechecker.IdleChecker{}, idlechecker.InvalidInput(w.Requirement().Operation().CodeOperation, w.in.Type+" is not a type of an idle checker")
	}
	if err := w.s.registry.CheckChange(nil, name, false); err != nil {
		return idlechecker.IdleChecker{}, err
	}
	settings, err := w.s.checkSettings(ctx, tx, kindCheck{op: w.Requirement().Operation().CodeOperation, typ: w.in.Type, raw: w.in.Settings, preset: w.in.MetricPresetID})
	if err != nil {
		return idlechecker.IdleChecker{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, settings: settings})
}

func (createWrite) AuditTargets(v idlechecker.IdleChecker) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an idle checker, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.IdleCheckerID) (idlechecker.IdleChecker, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each idle checker of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.IdleCheckerID) (query.Partial[entity.IdleCheckerID, idlechecker.IdleChecker], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays, a null description and a null metric
// preset are cleared. The type, the settings and the preset the row ends up with are checked as
// for a create.
func (s *Store) Update(ctx context.Context, id entity.IdleCheckerID, in idlechecker.UpdateInput) (idlechecker.IdleChecker, error) {
	return standard.Update(ctx, s.std, s.rows, idlechecker.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each idle checker of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []idlechecker.UpdateItem) (query.Partial[entity.IdleCheckerID, idlechecker.IdleChecker], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. The
// bindings and the checks of the sessions go with it.
func (s *Store) Purge(ctx context.Context, id entity.IdleCheckerID) (idlechecker.IdleChecker, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each idle checker of ids. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.IdleCheckerID) (query.Partial[entity.IdleCheckerID, idlechecker.IdleChecker], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
