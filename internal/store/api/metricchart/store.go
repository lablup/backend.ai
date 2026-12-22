package metricchartstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/metricchart/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DefaultMaxPerUser is the number of charts a user may have when Options sets none.
const DefaultMaxPerUser = 100

// Deps are the objects the app builds once and shares with the other stores, and the checker of
// the queries.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	Queries   metricchart.QueryChecker
}

// Options are the settings of the store.
type Options struct {
	// MaxPerUser is the number of charts a user may have. Zero means DefaultMaxPerUser.
	MaxPerUser int
}

// Store runs the operations of the metric charts. Build it with New.
type Store struct {
	env        pipeline.Env
	checker    metricchart.QueryChecker
	maxPerUser int
	q          *sqlgen.Queries
	spec       *search.Spec
	searcher   *search.Searcher[metricchart.Chart]
	orders     search.OrderMap[metricchart.OrderField]
}

// New returns the Store.
func New(d Deps, o Options) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("metric chart store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("metric chart store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("metric chart store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("metric chart store: Positions is required")
	case d.Queries == nil:
		return nil, errors.New("metric chart store: Queries is required")
	case o.MaxPerUser < 0:
		return nil, errors.New("metric chart store: MaxPerUser must not be negative")
	}
	if o.MaxPerUser == 0 {
		o.MaxPerUser = DefaultMaxPerUser
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.MetricCharts,
		Entity:    metricchart.Type(),
		ID:        schema.MetricChartsID,
		CreatedAt: schema.MetricChartsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.MetricChartsUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:        pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		checker:    d.Queries,
		maxPerUser: o.MaxPerUser,
		q:          sqlgen.New(),
		spec:       spec,
		searcher:   search.New(spec, scanner{}),
		orders: search.OrderMap[metricchart.OrderField]{
			metricchart.OrderRank:      search.Col(schema.MetricChartsRank),
			metricchart.OrderName:      search.Col(schema.MetricChartsName),
			metricchart.OrderCreatedAt: search.Col(schema.MetricChartsCreatedAt),
			metricchart.OrderUpdatedAt: search.Col(schema.MetricChartsUpdatedAt),
		},
	}, nil
}

func chartID(id uuid.UUID) metricchart.ID { return entity.NewFieldID[metricchart.Kind](id) }

// columns are the columns scanner reads, in order.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.MetricChartsID, schema.MetricChartsUserID, schema.MetricChartsTargetType, schema.MetricChartsTargetID,
		schema.MetricChartsSource, schema.MetricChartsName, schema.MetricChartsQuery, schema.MetricChartsUnit,
		schema.MetricChartsRank, schema.MetricChartsCreatedAt, schema.MetricChartsUpdatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (metricchart.Chart, error) {
	var m sqlgen.MetricChart
	if err := r.Scan(&m.ID, &m.UserID, &m.TargetType, &m.TargetID, &m.Source, &m.Name, &m.Query, &m.Unit,
		&m.Rank, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return metricchart.Chart{}, err
	}
	return chartOf(m), nil
}

// chartOf converts a row of metric_charts.
func chartOf(r sqlgen.MetricChart) metricchart.Chart {
	c := metricchart.Chart{
		ID: chartID(r.ID), UserID: r.UserID, TargetType: metricchart.TargetType(r.TargetType),
		Source: metricchart.Source(r.Source), Name: r.Name, Query: r.Query, Rank: r.Rank,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.TargetID.Valid {
		c.TargetID = &r.TargetID.UUID
	}
	if r.Unit.Valid {
		c.Unit = &r.Unit.String
	}
	return c
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func nullText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func (s *Store) searchQuery(in metricchart.SearchInput) (search.Query, error) {
	if in.Order == nil {
		in.Order = []query.Order[metricchart.OrderField]{{Field: metricchart.OrderRank, Direction: query.Asc}}
	}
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

// ScopedSearch reads the charts of the users of in.UserIDs, by rank unless in orders them. The
// permission is the READ of each user, or the global read of the charts when it does not pass
// (rbac.FieldRequirement).
func (s *Store) ScopedSearch(ctx context.Context, in metricchart.ScopedSearchInput) (query.Result[metricchart.Chart], error) {
	if err := in.Validate(); err != nil {
		return query.Result[metricchart.Chart]{}, err
	}
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in.SearchInput, owners: in.UserIDs})
}

// MySearch reads the charts of the acting user.
func (s *Store) MySearch(ctx context.Context, in metricchart.SearchInput) (query.Result[metricchart.Chart], error) {
	u, ok := requestUser(ctx)
	if !ok {
		return query.Result[metricchart.Chart]{}, noActor(errcode.Search)
	}
	return s.ScopedSearch(ctx, metricchart.ScopedSearchInput{UserIDs: []entity.UserID{u}, SearchInput: in})
}

type searchRead struct {
	s      *Store
	in     metricchart.SearchInput
	owners []entity.UserID
}

func (r searchRead) Requirement() rbac.Requirement {
	req := rbac.FieldRequirement{Global: metricchart.SearchOperation()}
	for _, o := range r.owners {
		req.Owners = append(req.Owners, rbac.SingleRequirement{Op: metricchart.ScopedSearchOperation(), ID: o.Runtime()})
	}
	return req
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[metricchart.Chart], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[metricchart.Chart]{}, err
	}
	scopes := make([]entity.RuntimeID, len(r.owners))
	for i, o := range r.owners {
		scopes[i] = o.Runtime()
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// ownersIn reads the user of each chart of ids in the transaction, in order. A chart that does
// not exist has the zero entity.RuntimeID.
func (s *Store) ownersIn(ctx context.Context, tx pgx.Tx, ids []metricchart.ID, op errcode.Operation) ([]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListMetricChartOwners(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, metricchart.Type(), op)
	}
	byID := make(map[metricchart.ID]entity.RuntimeID, len(rows))
	for _, r := range rows {
		byID[chartID(r.ID)] = r.UserID.Runtime()
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = byID[id]
	}
	return out, nil
}

// ownerIn is the user of the chart id, or NotFound.
func (s *Store) ownerIn(ctx context.Context, tx pgx.Tx, id metricchart.ID, op errcode.Operation) ([]entity.RuntimeID, error) {
	owners, err := s.ownersIn(ctx, tx, []metricchart.ID{id}, op)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(metricchart.Type(), op, errcode.NotFound)
	}
	return owners, nil
}

// Get returns a chart. The gate is the READ of its user, so a chart of a user the acting user
// cannot read is as if it did not exist.
func (s *Store) Get(ctx context.Context, id metricchart.ID) (metricchart.Chart, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id metricchart.ID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: metricchart.GetOperation()}
}

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerIn(ctx, tx, r.id, errcode.Read)
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricchart.Chart, error) {
	return r.s.read(ctx, tx, r.id)
}

func (s *Store) read(ctx context.Context, tx pgx.Tx, id metricchart.ID) (metricchart.Chart, error) {
	got, err := s.q.GetMetricChart(ctx, tx, id.UUID())
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Read)
	}
	return chartOf(got), nil
}

// BulkGet reads each chart of ids. One whose user the acting user cannot read, or that does not
// exist, is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []metricchart.ID) (query.Partial[metricchart.ID, metricchart.Chart], error) {
	if err := metricchart.ValidateBulkIDs(ids); err != nil {
		return query.Partial[metricchart.ID, metricchart.Chart]{}, err
	}
	return pipeline.ReadBulk(ctx, s.env, bulkGetRead{s: s, ids: ids})
}

type bulkGetRead struct {
	s   *Store
	ids []metricchart.ID
}

func (bulkGetRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: metricchart.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Items() []metricchart.ID { return r.ids }

// Targets is not called: the users are read by FieldOwners.
func (bulkGetRead) Targets(metricchart.ID) []entity.RuntimeID { return nil }

func (r bulkGetRead) FieldOwners(ctx context.Context, tx pgx.Tx, ids []metricchart.ID) ([]entity.RuntimeID, error) {
	return r.s.ownersIn(ctx, tx, ids, errcode.Read)
}

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx, id metricchart.ID) (metricchart.Chart, error) {
	return r.s.read(ctx, tx, id)
}

// userReady fails with a conflict when the user is not ready. A user that does not exist is
// NotFound.
//
// Every write locks the row of the user before a row of metric_charts, the order of the purge of
// a user (the user, then its charts by cascade). A create takes countLock, which holds back the
// other creates of the user so the count is exact; the other writes take shareLock.
func (s *Store) userReady(ctx context.Context, tx pgx.Tx, l userRowLock) error {
	var state string
	var err error
	switch l.lock {
	case shareLock:
		state, err = s.q.LockUserState(ctx, tx, l.user)
	case countLock:
		state, err = s.q.LockUserStateToCount(ctx, tx, l.user)
	}
	if err != nil {
		return db.TranslateError(err, metricchart.Type(), l.op)
	}
	if lifecycle.State(state) != lifecycle.StateReady {
		return metricchart.UserNotReady(l.op)
	}
	return nil
}

// userRowLock is the lock a write takes on the row of the user.
type userRowLock struct {
	user entity.UserID
	lock userLock
	op   errcode.Operation
}

type userLock int

const (
	shareLock userLock = iota
	countLock
)

// lockChart locks the user of the chart, which has to be ready, then the chart, and returns it.
func (s *Store) lockChart(ctx context.Context, tx pgx.Tx, id metricchart.ID, op errcode.Operation) (sqlgen.MetricChart, error) {
	rows, err := s.q.ListMetricChartOwners(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return sqlgen.MetricChart{}, db.TranslateError(err, metricchart.Type(), op)
	}
	if len(rows) == 0 {
		return sqlgen.MetricChart{}, errcode.NewEntity(metricchart.Type(), op, errcode.NotFound)
	}
	if err := s.userReady(ctx, tx, userRowLock{user: rows[0].UserID, lock: shareLock, op: op}); err != nil {
		return sqlgen.MetricChart{}, err
	}
	row, err := s.q.LockMetricChart(ctx, tx, id.UUID())
	if err != nil {
		return sqlgen.MetricChart{}, db.TranslateError(err, metricchart.Type(), op)
	}
	return row, nil
}
