package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Get returns a session, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.SessionID) (session.Session, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each session of ids. A session the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Session], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the name, the tag and the tier of a session that is not finished. The tier
// changes only while the session is pending.
func (s *Store) Update(ctx context.Context, id entity.SessionID, in session.UpdateInput) (session.Session, error) {
	return standard.Update(ctx, s.std, s.rows, session.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each session of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []session.UpdateItem) (query.Partial[entity.SessionID, session.Session], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// GlobalSearch searches the sessions of the whole table (superadmin). A filter with no state
// condition returns every state.
func (s *Store) GlobalSearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// sessionRows is the session table as the standard operations see it: standard.Rows,
// standard.Edit and standard.Searchable.
type sessionRows struct {
	s *Store
}

func (sessionRows) Type() entity.Type { return session.Type() }

func (sessionRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               session.GetOperation(),
		Update:            session.UpdateOperation(),
		BulkGet:           session.BulkGetOperation(),
		PartialBulkUpdate: session.PartialBulkUpdateOperation(),
	}
}

func (sessionRows) ValidateIDs(op errcode.Operation, ids []entity.SessionID) error {
	return session.ValidateBulkIDs(op, ids)
}

func (r sessionRows) Read(ctx context.Context, tx pgx.Tx, id entity.SessionID, op errcode.Operation) (session.Session, error) {
	got, err := r.s.q.GetSession(ctx, tx, id)
	if err != nil {
		return session.Session{}, db.TranslateError(err, session.Type(), op)
	}
	return toSession(got)
}

func (sessionRows) Updatable(cur session.Session) error {
	return session.CheckUpdatable(cur, session.UpdateInput{})
}

func (r sessionRows) UpdateRow(id entity.SessionID, in session.UpdateInput) row.Updater[session.Session] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (sessionRows) SearchOp() rbac.GlobalOp { return session.SearchOperation() }

func (r sessionRows) Searcher() *search.Searcher[session.Session] { return r.s.searcher }

func (r sessionRows) SearchQuery(in session.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// updateSpec is the row.Updater of the fields a user edits. The statement skips a finished
// session, and a tier change of a session that is not pending; the guard names the conflict.
type updateSpec struct {
	s  *Store
	id entity.SessionID
	in session.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[session.Session], error) {
	p := sqlgen.UpdateSessionParams{ID: u.id}
	if u.in.Name != nil {
		p.Name = pgtype.Text{String: *u.in.Name, Valid: true}
	}
	if tag, ok := u.in.Tag.Get(); ok {
		p.Tag = pgtype.Text{String: tag, Valid: true}
	}
	p.ClearTag = u.in.Tag.IsNull()
	if u.in.Tier != nil {
		p.Tier = pgtype.Int4{Int32: *u.in.Tier, Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateSession(ctx, tx, p))
	if err != nil {
		return row.Updated[session.Session]{}, db.TranslateError(err, session.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[session.Session]{}, nil
	}
	v, err := toSession(sqlgen.GetSessionRow(r))
	if err != nil {
		return row.Updated[session.Session]{}, err
	}
	return row.Updated[session.Session]{Value: v, Change: row.Changed}, nil
}

func (u updateSpec) Guards() []row.Guard { return []row.Guard{updatable(u)} }

// updatable holds for a session the input may change, and for a row that does not exist.
type updatable struct {
	s  *Store
	id entity.SessionID
	in session.UpdateInput
}

func (g updatable) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.s.q.GetSession(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, session.Type(), errcode.Update)
	}
	if !found {
		return true, nil
	}
	v, err := toSession(cur)
	if err != nil {
		return false, err
	}
	return session.CheckUpdatable(v, g.in) == nil, nil
}

func (g updatable) Err() error {
	return errcode.NewEntity(session.Type(), errcode.Update, errcode.Conflict).
		WithMsg("the session is finished, or is not pending and the tier changes")
}
