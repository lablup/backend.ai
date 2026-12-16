package sessiontemplatestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// sessionTemplateRows is the session_templates table as the standard operations see it:
// standard.Lifetime (the soft delete and the restore), standard.Immediate (the purge, at
// once), standard.Edit, standard.Searchable and standard.Filler.
type sessionTemplateRows struct {
	s *Store
}

func (sessionTemplateRows) Type() entity.Type { return sessiontemplate.Type() }

func (sessionTemplateRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   sessiontemplate.GetOperation(),
		Update:                sessiontemplate.UpdateOperation(),
		SoftDelete:            sessiontemplate.SoftDeleteOperation(),
		Restore:               sessiontemplate.RestoreOperation(),
		Purge:                 sessiontemplate.PurgeOperation(),
		BulkGet:               sessiontemplate.BulkGetOperation(),
		PartialBulkUpdate:     sessiontemplate.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: sessiontemplate.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    sessiontemplate.PartialBulkRestoreOperation(),
		PartialBulkPurge:      sessiontemplate.PartialBulkPurgeOperation(),
	}
}

func (sessionTemplateRows) ValidateIDs(op errcode.Operation, ids []entity.SessionTemplateID) error {
	return sessiontemplate.ValidateBulkIDs(op, ids)
}

// Read reads the template with its agents and kernel groups.
func (r sessionTemplateRows) Read(ctx context.Context, tx pgx.Tx, id entity.SessionTemplateID, op errcode.Operation) (sessiontemplate.SessionTemplate, error) {
	got, err := r.s.q.GetSessionTemplate(ctx, tx, id)
	if err != nil {
		return sessiontemplate.SessionTemplate{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	return r.s.withChildren(ctx, tx, toTemplate(got), op)
}

func (s *Store) withChildren(ctx context.Context, tx pgx.Tx, t sessiontemplate.SessionTemplate, op errcode.Operation) (sessiontemplate.SessionTemplate, error) {
	items := []sessiontemplate.SessionTemplate{t}
	if err := s.fill(ctx, tx, items); err != nil {
		return sessiontemplate.SessionTemplate{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	return items[0], nil
}

// Fill sets the children of the items of a search page.
func (r sessionTemplateRows) Fill(ctx context.Context, tx pgx.Tx, items []sessiontemplate.SessionTemplate) error {
	if err := r.s.fill(ctx, tx, items); err != nil {
		return db.TranslateError(err, sessiontemplate.Type(), errcode.Search)
	}
	return nil
}

// Lock reads the row of id and holds its lock until the end of the transaction. A template that
// is not deleted is a conflict of the purge.
func (r sessionTemplateRows) Lock(ctx context.Context, tx pgx.Tx, id entity.SessionTemplateID, op errcode.Operation) (sessiontemplate.SessionTemplate, error) {
	got, err := r.s.q.LockSessionTemplate(ctx, tx, id)
	if err != nil {
		return sessiontemplate.SessionTemplate{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	if lifecycle.State(got.State) != lifecycle.StateDeleted {
		return sessiontemplate.SessionTemplate{}, sessiontemplate.PurgeNotDeleted()
	}
	return r.s.withChildren(ctx, tx, toTemplate(tplRow(got)), op)
}

func (r sessionTemplateRows) PurgeRow(id entity.SessionTemplateID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (sessionTemplateRows) Updatable(cur sessiontemplate.SessionTemplate) error {
	if cur.State != lifecycle.StateReady {
		return lifecycle.New(sessiontemplate.Type()).Update()
	}
	return nil
}

func (r sessionTemplateRows) UpdateRow(id entity.SessionTemplateID, in sessiontemplate.UpdateInput) row.Updater[sessiontemplate.SessionTemplate] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r sessionTemplateRows) SoftDeleteRow(id entity.SessionTemplateID) row.Updater[sessiontemplate.SessionTemplate] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete}
}

func (r sessionTemplateRows) RestoreRow(id entity.SessionTemplateID) row.Updater[sessiontemplate.SessionTemplate] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore}
}

// RequestPurgeRow is not used: a template has no desired state and the purge deletes the row at
// once (PurgeRow). It is a conflict.
func (r sessionTemplateRows) RequestPurgeRow(id entity.SessionTemplateID) row.PurgeRequester[sessiontemplate.SessionTemplate] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Purge}
}

func (sessionTemplateRows) SearchOp() rbac.GlobalOp { return sessiontemplate.SearchOperation() }

func (r sessionTemplateRows) Searcher() *search.Searcher[sessiontemplate.SessionTemplate] {
	return r.s.searcher
}

func (r sessionTemplateRows) SearchQuery(in sessiontemplate.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
