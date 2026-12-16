package loginsessionstore

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/loginsession/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the login sessions. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[loginsession.LoginSession]
	orders   search.OrderMap[loginsession.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("login session store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("login session store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("login session store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("login session store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.LoginSessions,
		Entity:    loginsession.Type(),
		ID:        schema.LoginSessionsID,
		CreatedAt: schema.LoginSessionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.LoginSessionsUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[loginsession.OrderField]{
			loginsession.OrderCreatedAt: search.Col(schema.LoginSessionsCreatedAt),
		},
	}, nil
}

func sessionID(id uuid.UUID) entity.LoginSessionID {
	return entity.NewFieldID[entity.LoginSessionKind](id)
}

// columns are the columns scanner reads, in order. The token hash is not among them.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.LoginSessionsID, schema.LoginSessionsUserID, schema.LoginSessionsLoginClientTypeID, schema.LoginSessionsStatus,
		schema.LoginSessionsLastAccessedAt, schema.LoginSessionsInvalidatedAt, schema.LoginSessionsCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (loginsession.LoginSession, error) {
	var s loginsession.LoginSession
	var id uuid.UUID
	var status string
	if err := r.Scan(&id, &s.UserID, &s.LoginClientTypeID, &status, &s.LastAccessedAt, &s.InvalidatedAt, &s.CreatedAt); err != nil {
		return loginsession.LoginSession{}, err
	}
	s.ID, s.Status = sessionID(id), loginsession.Status(status)
	return s, nil
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// sessionOf converts a row of login_sessions.
func sessionOf(r sqlgen.GetLoginSessionRow) loginsession.LoginSession {
	return loginsession.LoginSession{
		ID: sessionID(r.ID), UserID: r.UserID, LoginClientTypeID: r.LoginClientTypeID, Status: loginsession.Status(r.Status),
		LastAccessedAt: timePtr(r.LastAccessedAt), InvalidatedAt: timePtr(r.InvalidatedAt), CreatedAt: r.CreatedAt.Time,
	}
}

func (s *Store) searchQuery(in loginsession.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// GlobalSearch reads one page of the sessions of every user. The gate is the global READ of the
// sessions.
func (s *Store) GlobalSearch(ctx context.Context, in loginsession.SearchInput) (query.Result[loginsession.LoginSession], error) {
	if err := denyActingAs(ctx, errcode.Search); err != nil {
		return query.Result[loginsession.LoginSession]{}, err
	}
	return pipeline.Read(ctx, s.env, globalRead{s: s, in: in})
}

type globalRead struct {
	s  *Store
	in loginsession.SearchInput
}

func (globalRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: loginsession.SearchOperation()}
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[loginsession.LoginSession], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[loginsession.LoginSession]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

// ScopedSearch reads the sessions of the users of in.UserIDs. The permission is the READ of each
// user, or the global read of the sessions when it does not pass (rbac.FieldRequirement). A user
// who may not read another user is refused.
func (s *Store) ScopedSearch(ctx context.Context, in loginsession.ScopedSearchInput) (query.Result[loginsession.LoginSession], error) {
	if err := denyActingAs(ctx, errcode.Search); err != nil {
		return query.Result[loginsession.LoginSession]{}, err
	}
	if err := in.Validate(); err != nil {
		return query.Result[loginsession.LoginSession]{}, err
	}
	return pipeline.Read(ctx, s.env, scopedRead{s: s, in: in.SearchInput, owners: in.UserIDs})
}

// MySearch reads the sessions of the acting user.
func (s *Store) MySearch(ctx context.Context, in loginsession.SearchInput) (query.Result[loginsession.LoginSession], error) {
	u, ok := requestUser(ctx)
	if !ok {
		return query.Result[loginsession.LoginSession]{}, noActor(errcode.Search)
	}
	return s.ScopedSearch(ctx, loginsession.ScopedSearchInput{UserIDs: []entity.UserID{u}, SearchInput: in})
}

type scopedRead struct {
	s      *Store
	in     loginsession.SearchInput
	owners []entity.UserID
}

func (r scopedRead) Requirement() rbac.Requirement {
	req := rbac.FieldRequirement{Global: loginsession.SearchOperation()}
	for _, o := range r.owners {
		req.Owners = append(req.Owners, rbac.SingleRequirement{Op: loginsession.ScopedSearchOperation(), ID: o.Runtime()})
	}
	return req
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[loginsession.LoginSession], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[loginsession.LoginSession]{}, err
	}
	scopes := make([]entity.RuntimeID, len(r.owners))
	for i, o := range r.owners {
		scopes[i] = o.Runtime()
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// ownersIn reads the user of each session of ids in the transaction, in order. A session that
// does not exist has the zero entity.RuntimeID.
func (s *Store) ownersIn(ctx context.Context, tx pgx.Tx, ids []entity.LoginSessionID, op errcode.Operation) ([]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListLoginSessionOwners(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, loginsession.Type(), op)
	}
	byID := make(map[entity.LoginSessionID]entity.RuntimeID, len(rows))
	for _, r := range rows {
		byID[sessionID(r.ID)] = r.UserID.Runtime()
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = byID[id]
	}
	return out, nil
}
