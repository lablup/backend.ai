package sessiongroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// sessionGroupRows is the session_groups table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Searchable and standard.Immediate.
type sessionGroupRows struct {
	s *Store
}

func (sessionGroupRows) Type() entity.Type { return sessiongroup.Type() }

func (sessionGroupRows) Ops() standard.Ops {
	return standard.Ops{
		Get:              sessiongroup.GetOperation(),
		Update:           sessiongroup.UpdateOperation(),
		Purge:            sessiongroup.PurgeOperation(),
		BulkGet:          sessiongroup.BulkGetOperation(),
		PartialBulkPurge: sessiongroup.PartialBulkPurgeOperation(),
	}
}

func (sessionGroupRows) ValidateIDs(op errcode.Operation, ids []entity.SessionGroupID) error {
	return sessiongroup.ValidateBulkIDs(op, ids)
}

// Read reads the row of id. A read for the get answers NotFound for a group a replica group
// owns; an update or a purge reads it as it is.
func (r sessionGroupRows) Read(ctx context.Context, tx pgx.Tx, id entity.SessionGroupID, op errcode.Operation) (sessiongroup.SessionGroup, error) {
	got, err := r.s.q.GetSessionGroup(ctx, tx, id)
	if err != nil {
		return sessiongroup.SessionGroup{}, db.TranslateError(err, sessiongroup.Type(), op)
	}
	if got.OwnedByReplicaGroup && op == errcode.Read {
		return sessiongroup.SessionGroup{}, errcode.NewEntity(sessiongroup.Type(), op, errcode.NotFound)
	}
	return fromGet(got).group(), nil
}

// Lock reads the row of id and holds its lock until the end of the transaction.
func (r sessionGroupRows) Lock(ctx context.Context, tx pgx.Tx, id entity.SessionGroupID, op errcode.Operation) (sessiongroup.SessionGroup, error) {
	got, err := r.s.q.LockSessionGroup(ctx, tx, id)
	if err != nil {
		return sessiongroup.SessionGroup{}, db.TranslateError(err, sessiongroup.Type(), op)
	}
	return fromGet(getRow(got)).group(), nil
}

func (r sessionGroupRows) PurgeRow(id entity.SessionGroupID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (sessionGroupRows) Updatable(sessiongroup.SessionGroup) error { return nil }

func (r sessionGroupRows) UpdateRow(id entity.SessionGroupID, in sessiongroup.UpdateInput) row.Updater[sessiongroup.SessionGroup] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (sessionGroupRows) SearchOp() rbac.GlobalOp { return sessiongroup.SearchOperation() }

func (r sessionGroupRows) Searcher() *search.Searcher[sessiongroup.SessionGroup] { return r.s.searcher }

func (r sessionGroupRows) SearchQuery(in sessiongroup.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill sets the domain of the groups of a page.
func (r sessionGroupRows) Fill(ctx context.Context, tx pgx.Tx, items []sessiongroup.SessionGroup) error {
	return r.s.fill(ctx, tx, items)
}
