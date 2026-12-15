package loginclienttypestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// loginClientTypeRows is the login client type table as the standard operations see it:
// standard.Rows, standard.Edit and standard.Searchable. The table has no state, so it has no
// soft delete, restore or purge request.
type loginClientTypeRows struct {
	s *Store
}

func (loginClientTypeRows) Type() entity.Type { return loginclienttype.Type() }

func (loginClientTypeRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               loginclienttype.GetOperation(),
		Update:            loginclienttype.UpdateOperation(),
		Purge:             loginclienttype.PurgeOperation(),
		BulkGet:           loginclienttype.BulkGetOperation(),
		PartialBulkUpdate: loginclienttype.PartialBulkUpdateOperation(),
		PartialBulkPurge:  loginclienttype.PartialBulkPurgeOperation(),
	}
}

func (loginClientTypeRows) ValidateIDs(op errcode.Operation, ids []entity.LoginClientTypeID) error {
	return loginclienttype.ValidateBulkIDs(op, ids)
}

func (r loginClientTypeRows) Read(ctx context.Context, tx pgx.Tx, id entity.LoginClientTypeID, op errcode.Operation) (loginclienttype.LoginClientType, error) {
	got, err := r.s.q.GetLoginClientType(ctx, tx, id)
	if err != nil {
		return loginclienttype.LoginClientType{}, db.TranslateError(err, loginclienttype.Type(), op)
	}
	return toLoginClientType(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r loginClientTypeRows) Lock(ctx context.Context, tx pgx.Tx, id entity.LoginClientTypeID, op errcode.Operation) (loginclienttype.LoginClientType, error) {
	got, err := r.s.q.LockLoginClientType(ctx, tx, id)
	if err != nil {
		return loginclienttype.LoginClientType{}, db.TranslateError(err, loginclienttype.Type(), op)
	}
	return toLoginClientType(got), nil
}

func (r loginClientTypeRows) PurgeRow(id entity.LoginClientTypeID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (loginClientTypeRows) Updatable(loginclienttype.LoginClientType) error { return nil }

func (r loginClientTypeRows) UpdateRow(id entity.LoginClientTypeID, in loginclienttype.UpdateInput) row.Updater[loginclienttype.LoginClientType] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (loginClientTypeRows) SearchOp() rbac.GlobalOp { return loginclienttype.SearchOperation() }

func (r loginClientTypeRows) Searcher() *search.Searcher[loginclienttype.LoginClientType] {
	return r.s.searcher
}

func (r loginClientTypeRows) SearchQuery(in loginclienttype.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
