package modelcardstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/modelcard/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// cardRows is the model card table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate, standard.Searchable and standard.Filler. The table has no
// state, so it has no soft delete, restore or purge request.
type cardRows struct {
	s *Store
}

func (cardRows) Type() entity.Type { return modelcard.Type() }

func (cardRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               modelcard.GetOperation(),
		Update:            modelcard.UpdateOperation(),
		Purge:             modelcard.PurgeOperation(),
		BulkGet:           modelcard.BulkGetOperation(),
		PartialBulkUpdate: modelcard.PartialBulkUpdateOperation(),
		PartialBulkPurge:  modelcard.PartialBulkPurgeOperation(),
	}
}

func (cardRows) ValidateIDs(op errcode.Operation, ids []entity.ModelCardID) error {
	return modelcard.ValidateBulkIDs(op, ids)
}

func (r cardRows) Read(ctx context.Context, tx pgx.Tx, id entity.ModelCardID, op errcode.Operation) (modelcard.ModelCard, error) {
	got, err := r.s.q.GetModelCard(ctx, tx, id)
	if err != nil {
		return modelcard.ModelCard{}, db.TranslateError(err, modelcard.Type(), op)
	}
	return r.s.withRequirements(ctx, tx, toCard(got))
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r cardRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ModelCardID, op errcode.Operation) (modelcard.ModelCard, error) {
	got, err := r.s.q.LockModelCard(ctx, tx, id)
	if err != nil {
		return modelcard.ModelCard{}, db.TranslateError(err, modelcard.Type(), op)
	}
	return r.s.withRequirements(ctx, tx, toCard(sqlgen.GetModelCardRow(got)))
}

func (r cardRows) PurgeRow(id entity.ModelCardID) row.Purger { return purgeSpec{q: r.s.q, id: id} }

func (cardRows) Updatable(modelcard.ModelCard) error { return nil }

func (r cardRows) UpdateRow(id entity.ModelCardID, in modelcard.UpdateInput) row.Updater[modelcard.ModelCard] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (cardRows) SearchOp() rbac.GlobalOp { return modelcard.SearchOperation() }

func (r cardRows) Searcher() *search.Searcher[modelcard.ModelCard] { return r.s.searcher }

func (r cardRows) SearchQuery(in modelcard.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill reads the requirements of the cards of a page.
func (r cardRows) Fill(ctx context.Context, tx pgx.Tx, items []modelcard.ModelCard) error {
	return r.s.fill(ctx, tx, items)
}
