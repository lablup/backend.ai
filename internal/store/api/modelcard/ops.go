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
// requirements that are sent replace the stored ones as a whole. A new virtual folder needs its
// READ besides UPDATE on the card, and is checked as at the create.
func (s *Store) Update(ctx context.Context, id entity.ModelCardID, in modelcard.UpdateInput) (modelcard.ModelCard, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the READ of a new virtual
// folder in References.
type updateWrite struct {
	s  *Store
	id entity.ModelCardID
	in modelcard.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: modelcard.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement {
	if w.in.VFolderID == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: modelcard.VFolderReadOperation(errcode.Update), ID: w.in.VFolderID.Runtime()}}
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (modelcard.ModelCard, error) {
	if err := w.in.Validate(); err != nil {
		return modelcard.ModelCard{}, err
	}
	if w.in.IsEmpty() {
		return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	}
	u, err := row.Update(ctx, tx, w.s.rows.UpdateRow(w.id, w.in))
	if err != nil {
		return modelcard.ModelCard{}, err
	}
	if u.Change == row.Missing {
		return modelcard.ModelCard{}, errcode.NewEntity(modelcard.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// PartialBulkUpdate updates each model card of items. An item that fails is in Failed and does
// not undo the others. A bulk write has no References, so an item that changes the virtual
// folder runs as an Update of its own, and the other items run as one bulk write. An error of
// an item that is not an entity error is returned as the error of the call; the items done
// before it stay committed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []modelcard.UpdateItem) (cardResult, error) {
	var plain, moving []modelcard.UpdateItem
	for _, it := range items {
		if it.Input.VFolderID != nil {
			moving = append(moving, it)
		} else {
			plain = append(plain, it)
		}
	}
	if len(moving) == 0 {
		return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	}
	ids := make([]entity.ModelCardID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := modelcard.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return cardResult{}, err
	}
	done := make(map[entity.ModelCardID]modelcard.ModelCard, len(items))
	failed := make(map[entity.ModelCardID]query.Failure[entity.ModelCardID], len(items))
	if len(plain) > 0 {
		res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, plain)
		if err != nil {
			return cardResult{}, err
		}
		for _, c := range res.Successes {
			done[c.ID] = c
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range moving {
		c, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return cardResult{}, err
			}
			failed[it.ID] = query.Failure[entity.ModelCardID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = c
	}
	var out cardResult
	for _, it := range items {
		if c, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, c)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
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
