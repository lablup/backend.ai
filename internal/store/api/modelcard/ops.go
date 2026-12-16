package modelcardstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

type cardResult = query.Partial[entity.ModelCardID, modelcard.ModelCard]

// Create makes a model card in a model-store project with its requirements and its permission
// graph node. The gate is the CREATE of model cards in the scope of the project, and the READ
// of the virtual folder. A taken name in the project is a conflict.
func (s *Store) Create(ctx context.Context, in modelcard.CreateInput) (modelcard.ModelCard, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in modelcard.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: modelcard.CreateOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
}

// References are the READ of the virtual folder the card names.
func (w createWrite) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.SingleRequirement{Op: modelcard.VFolderReadOperation(errcode.Create), ID: w.in.VFolderID.Runtime()}}
}

func (createWrite) AuditTargets(v modelcard.ModelCard) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (modelcard.ModelCard, error) {
	if err := w.in.Validate(); err != nil {
		return modelcard.ModelCard{}, err
	}
	return row.Create(ctx, w.s.graph, tx, newCreateSpec(ctx, w.s, w.in))
}

// Get returns a model card, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ModelCardID) (modelcard.ModelCard, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each model card of ids. One the acting user cannot read or that does not exist
// is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ModelCardID) (cardResult, error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays and a null text is cleared. The
// requirements that are sent replace the stored ones as a whole. A new virtual folder is
// checked as at the create.
func (s *Store) Update(ctx context.Context, id entity.ModelCardID, in modelcard.UpdateInput) (modelcard.ModelCard, error) {
	return standard.Update(ctx, s.std, s.rows, modelcard.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each model card of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []modelcard.UpdateItem) (cardResult, error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row, its requirements and its graph node in the request, and returns the
// row as it was.
func (s *Store) Purge(ctx context.Context, id entity.ModelCardID) (modelcard.ModelCard, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ModelCardID) (cardResult, error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
