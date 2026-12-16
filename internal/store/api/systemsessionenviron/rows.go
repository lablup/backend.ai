package systemsessionenvironstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// systemSessionEnvironRows is the system_session_environ table as the standard operations see
// it: standard.Lifetime for the delete and the restore, standard.Edit, standard.Searchable and
// standard.Immediate for the purge. The table has no desired_state, so there is no purge
// request: RequestPurgeRow is not called.
type systemSessionEnvironRows struct {
	s *Store
}

func (systemSessionEnvironRows) Type() entity.Type { return systemsessionenviron.Type() }

func (systemSessionEnvironRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   systemsessionenviron.GetOperation(),
		Update:                systemsessionenviron.UpdateOperation(),
		SoftDelete:            systemsessionenviron.SoftDeleteOperation(),
		Restore:               systemsessionenviron.RestoreOperation(),
		Purge:                 systemsessionenviron.PurgeOperation(),
		BulkGet:               systemsessionenviron.BulkGetOperation(),
		PartialBulkSoftDelete: systemsessionenviron.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    systemsessionenviron.PartialBulkRestoreOperation(),
		PartialBulkPurge:      systemsessionenviron.PartialBulkPurgeOperation(),
	}
}

func (systemSessionEnvironRows) ValidateIDs(op errcode.Operation, ids []entity.SystemSessionEnvironID) error {
	return systemsessionenviron.ValidateBulkIDs(op, ids)
}

func (r systemSessionEnvironRows) Read(ctx context.Context, tx pgx.Tx, id entity.SystemSessionEnvironID, op errcode.Operation) (systemsessionenviron.SystemSessionEnviron, error) {
	got, err := r.s.q.GetSystemSessionEnviron(ctx, tx, id)
	if err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, db.TranslateError(err, systemsessionenviron.Type(), op)
	}
	return environRow(got).environ(r.s.public.UUID), nil
}

func (r systemSessionEnvironRows) Lock(ctx context.Context, tx pgx.Tx, id entity.SystemSessionEnvironID, op errcode.Operation) (systemsessionenviron.SystemSessionEnviron, error) {
	got, err := r.s.q.LockSystemSessionEnviron(ctx, tx, id)
	if err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, db.TranslateError(err, systemsessionenviron.Type(), op)
	}
	return environRow(got).environ(r.s.public.UUID), nil
}

func (r systemSessionEnvironRows) PurgeRow(id entity.SystemSessionEnvironID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (systemSessionEnvironRows) Updatable(cur systemsessionenviron.SystemSessionEnviron) error {
	if cur.State != "ready" {
		return systemsessionenviron.DeletedUpdate()
	}
	return nil
}

func (r systemSessionEnvironRows) UpdateRow(id entity.SystemSessionEnvironID, in systemsessionenviron.UpdateInput) row.Updater[systemsessionenviron.SystemSessionEnviron] {
	return updateSpec{q: r.s.q, id: id, in: in, public: r.s.public.UUID}
}

func (r systemSessionEnvironRows) SoftDeleteRow(id entity.SystemSessionEnvironID) row.Updater[systemsessionenviron.SystemSessionEnviron] {
	return lifetimeSpec{q: r.s.q, id: id, restore: false, public: r.s.public.UUID}
}

func (r systemSessionEnvironRows) RestoreRow(id entity.SystemSessionEnvironID) row.Updater[systemsessionenviron.SystemSessionEnviron] {
	return lifetimeSpec{q: r.s.q, id: id, restore: true, public: r.s.public.UUID}
}

func (r systemSessionEnvironRows) RequestPurgeRow(id entity.SystemSessionEnvironID) row.PurgeRequester[systemsessionenviron.SystemSessionEnviron] {
	return noPurgeRequest{id: id}
}

func (systemSessionEnvironRows) SearchOp() rbac.GlobalOp {
	return systemsessionenviron.SearchOperation()
}

func (r systemSessionEnvironRows) Searcher() *search.Searcher[systemsessionenviron.SystemSessionEnviron] {
	return r.s.searcher
}

func (r systemSessionEnvironRows) SearchQuery(in systemsessionenviron.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
