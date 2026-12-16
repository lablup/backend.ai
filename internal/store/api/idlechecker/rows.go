package idlecheckerstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/idlechecker/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// idleCheckerRows is the idle checker table as the standard operations see it:
// standard.Rows, standard.Immediate, standard.Edit and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type idleCheckerRows struct {
	s *Store
}

func (idleCheckerRows) Type() entity.Type { return idlechecker.Type() }

func (idleCheckerRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               idlechecker.GetOperation(),
		Update:            idlechecker.UpdateOperation(),
		Purge:             idlechecker.PurgeOperation(),
		BulkGet:           idlechecker.BulkGetOperation(),
		PartialBulkUpdate: idlechecker.PartialBulkUpdateOperation(),
		PartialBulkPurge:  idlechecker.PartialBulkPurgeOperation(),
	}
}

func (idleCheckerRows) ValidateIDs(op errcode.Operation, ids []entity.IdleCheckerID) error {
	return idlechecker.ValidateBulkIDs(op, ids)
}

func (r idleCheckerRows) Read(ctx context.Context, tx pgx.Tx, id entity.IdleCheckerID, op errcode.Operation) (idlechecker.IdleChecker, error) {
	got, err := r.s.q.GetIdleChecker(ctx, tx, id)
	if err != nil {
		return idlechecker.IdleChecker{}, db.TranslateError(err, idlechecker.Type(), op)
	}
	return toIdleChecker(got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r idleCheckerRows) Lock(ctx context.Context, tx pgx.Tx, id entity.IdleCheckerID, op errcode.Operation) (idlechecker.IdleChecker, error) {
	got, err := r.s.q.LockIdleChecker(ctx, tx, id)
	if err != nil {
		return idlechecker.IdleChecker{}, db.TranslateError(err, idlechecker.Type(), op)
	}
	return toIdleChecker(sqlgen.GetIdleCheckerRow(got))
}

func (r idleCheckerRows) PurgeRow(id entity.IdleCheckerID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (idleCheckerRows) Updatable(idlechecker.IdleChecker) error { return nil }

func (r idleCheckerRows) UpdateRow(id entity.IdleCheckerID, in idlechecker.UpdateInput) row.Updater[idlechecker.IdleChecker] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (idleCheckerRows) SearchOp() rbac.GlobalOp { return idlechecker.SearchOperation() }

func (r idleCheckerRows) Searcher() *search.Searcher[idlechecker.IdleChecker] {
	return r.s.searcher
}

func (r idleCheckerRows) SearchQuery(in idlechecker.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
