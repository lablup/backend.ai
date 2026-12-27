package userstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// userRows is the users table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.BulkRows.
type userRows struct {
	s *Store
}

func (userRows) Type() entity.Type { return user.Type() }

func (userRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   user.GetOperation(),
		Update:                user.UpdateOperation(),
		SoftDelete:            user.SoftDeleteOperation(),
		Restore:               user.RestoreOperation(),
		Purge:                 user.PurgeOperation(),
		BulkGet:               user.BulkGetOperation(),
		PartialBulkUpdate:     user.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: user.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    user.PartialBulkRestoreOperation(),
		PartialBulkPurge:      user.PartialBulkPurgeOperation(),
	}
}

func (userRows) ValidateIDs(op errcode.Operation, ids []entity.UserID) error {
	return user.ValidateBulkIDs(op, ids)
}

func (r userRows) Read(ctx context.Context, tx pgx.Tx, id entity.UserID, op errcode.Operation) (user.User, error) {
	got, err := r.s.q.GetUser(ctx, tx, id)
	if err != nil {
		return user.User{}, db.TranslateError(err, user.Type(), op)
	}
	return toUser(got), nil
}

// ReadMany reads the users of ids in one statement.
func (r userRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.UserID, op errcode.Operation) (map[entity.UserID]user.User, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListUsersByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, user.Type(), op)
	}
	out := make(map[entity.UserID]user.User, len(rows))
	for _, got := range rows {
		out[got.ID] = toUser(sqlgen.GetUserRow(got))
	}
	return out, nil
}

func (userRows) Updatable(cur user.User) error {
	return user.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r userRows) UpdateRow(id entity.UserID, in user.UpdateInput) row.Updater[user.User] {
	return updateSpec{q: r.s.q, id: id, in: in, hasher: r.s.hasher, graph: r.s.graph}
}

func (r userRows) SoftDeleteRow(id entity.UserID) row.Updater[user.User] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.SoftDelete, statement: softDeleteStatement{}}
}

func (r userRows) RestoreRow(id entity.UserID) row.Updater[user.User] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Restore, statement: restoreStatement{}}
}

func (r userRows) RequestPurgeRow(id entity.UserID) row.PurgeRequester[user.User] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Purge, statement: purgeRequestStatement{}}
}

func (userRows) SearchOp() rbac.GlobalOp { return user.SearchOperation() }

func (r userRows) Searcher() *search.Searcher[user.User] { return r.s.searcher }

func (r userRows) SearchQuery(in user.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
