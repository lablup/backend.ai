package errorlogstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/errorlog/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the error log. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[errorlog.ErrorLog]
	orders   search.OrderMap[errorlog.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("error log store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("error log store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("error log store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("error log store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ErrorLogs,
		Entity:    errorlog.Type(),
		ID:        schema.ErrorLogsID,
		CreatedAt: schema.ErrorLogsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.ErrorLogsUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders:   search.OrderMap[errorlog.OrderField]{errorlog.OrderCreatedAt: search.Col(schema.ErrorLogsCreatedAt)},
	}, nil
}

func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ErrorLogsID, schema.ErrorLogsUserID, schema.ErrorLogsSeverity, schema.ErrorLogsSource,
		schema.ErrorLogsMessage, schema.ErrorLogsContextLang, schema.ErrorLogsContextEnv, schema.ErrorLogsRequestURL,
		schema.ErrorLogsRequestStatus, schema.ErrorLogsTraceback, schema.ErrorLogsIsCleared, schema.ErrorLogsCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (errorlog.ErrorLog, error) {
	var l errorlog.ErrorLog
	var id uuid.UUID
	var severity string
	if err := r.Scan(&id, &l.UserID, &severity, &l.Source, &l.Message, &l.ContextLang, &l.ContextEnv,
		&l.RequestURL, &l.RequestStatus, &l.Traceback, &l.IsCleared, &l.CreatedAt); err != nil {
		return errorlog.ErrorLog{}, err
	}
	l.ID = entity.NewFieldID[entity.ErrorLogKind](id)
	l.Severity = errorlog.Severity(severity)
	return l, nil
}

// Create makes an error log owned by the acting user. The permission is the update of that
// user.
func (s *Store) Create(ctx context.Context, in errorlog.CreateInput) (errorlog.ErrorLog, error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return errorlog.ErrorLog{}, errcode.NewEntity(errorlog.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Write(ctx, s.env, create{s: s, owner: u.ID, in: in})
}

type create struct {
	s     *Store
	owner entity.UserID
	in    errorlog.CreateInput
}

func (w create) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: errorlog.CreateOperation(), ID: w.owner.Runtime()}
}

func (w create) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (errorlog.ErrorLog, error) {
	if err := w.in.Validate(); err != nil {
		return errorlog.ErrorLog{}, err
	}
	return row.CreateField(ctx, tx, w.owner.Runtime(), fieldCreator(w))
}

// fieldCreator is the row.FieldCreator of an error log.
type fieldCreator struct {
	s     *Store
	owner entity.UserID
	in    errorlog.CreateInput
}

func (c fieldCreator) InsertField(ctx context.Context, tx pgx.Tx, _ entity.RuntimeID) (errorlog.ErrorLog, error) {
	p := sqlgen.CreateErrorLogParams{
		UserID: &c.owner, Severity: string(c.in.Severity), Source: c.in.Source, Message: c.in.Message,
		ContextLang: c.in.ContextLang, ContextEnv: c.in.ContextEnv,
	}
	if c.in.RequestURL != nil {
		p.RequestUrl = pgtype.Text{String: *c.in.RequestURL, Valid: true}
	}
	if c.in.RequestStatus != nil {
		p.RequestStatus = pgtype.Int4{Int32: *c.in.RequestStatus, Valid: true}
	}
	if c.in.Traceback != nil {
		p.Traceback = pgtype.Text{String: *c.in.Traceback, Valid: true}
	}
	got, err := c.s.q.CreateErrorLog(ctx, tx, p)
	if err != nil {
		return errorlog.ErrorLog{}, db.TranslateError(err, errorlog.Type(), errcode.Create)
	}
	return logOf(got), nil
}

// logOf converts a row of error_logs.
func logOf(got sqlgen.CreateErrorLogRow) errorlog.ErrorLog {
	l := errorlog.ErrorLog{
		ID: entity.NewFieldID[entity.ErrorLogKind](got.ID), UserID: got.UserID, Severity: errorlog.Severity(got.Severity),
		Source: got.Source, Message: got.Message, ContextLang: got.ContextLang, ContextEnv: got.ContextEnv,
		IsCleared: got.IsCleared, CreatedAt: got.CreatedAt.Time,
	}
	if got.RequestUrl.Valid {
		l.RequestURL = &got.RequestUrl.String
	}
	if got.RequestStatus.Valid {
		l.RequestStatus = &got.RequestStatus.Int32
	}
	if got.Traceback.Valid {
		l.Traceback = &got.Traceback.String
	}
	return l
}

func (fieldCreator) Preconditions() []row.Precondition { return nil }

// GlobalSearch reads the error logs of every user, after the global read.
func (s *Store) GlobalSearch(ctx context.Context, in errorlog.SearchInput) (query.Result[errorlog.ErrorLog], error) {
	return standard.GlobalSearch(ctx, standard.Env{Pipeline: s.env}, searchRows{s: s}, in)
}

// searchRows is the error log table as standard.Searchable sees it.
type searchRows struct{ s *Store }

func (searchRows) SearchOp() rbac.GlobalOp { return errorlog.SearchOperation() }

func (r searchRows) Searcher() *search.Searcher[errorlog.ErrorLog] { return r.s.searcher }

func (r searchRows) SearchQuery(in errorlog.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (s *Store) searchQuery(in errorlog.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where, err := filterCond(in.Filter)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: where, Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// ScopedSearch reads the error logs of one user, after the read of that user or the global
// read. Without a condition on is_cleared it leaves out the cleared logs.
func (s *Store) ScopedSearch(ctx context.Context, in errorlog.ScopedSearchInput) (query.Result[errorlog.ErrorLog], error) {
	owner := in.UserID.Runtime()
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in.SearchInput, owner: owner})
}

type searchRead struct {
	s     *Store
	in    errorlog.SearchInput
	owner entity.RuntimeID
}

func (r searchRead) Requirement() rbac.Requirement {
	return rbac.FieldRequirement{
		Owners: []rbac.SingleRequirement{{Op: errorlog.ScopedSearchOperation(), ID: r.owner}},
		Global: errorlog.SearchOperation(),
	}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[errorlog.ErrorLog], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[errorlog.ErrorLog]{}, err
	}
	if !setsIsCleared(r.in.Filter) {
		q.Where = search.And(q.Where, search.Eq(schema.ErrorLogsIsCleared, false))
	}
	return r.s.searcher.Scoped(ctx, tx, []entity.RuntimeID{r.owner}, q)
}

// setsIsCleared reports whether the filter has a condition on is_cleared at its top level
// or in a nested filter.
func setsIsCleared(f errorlog.Filter) bool {
	if f.IsCleared != nil {
		return true
	}
	for _, list := range [][]errorlog.Filter{f.And, f.Or, f.Not} {
		for _, c := range list {
			if setsIsCleared(c) {
				return true
			}
		}
	}
	return false
}
