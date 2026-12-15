package appconfigstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/appconfig/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// AllowListStore runs the operations of the app config allow list item. Build it with
// NewAllowList.
type AllowListStore struct {
	std      standard.Env
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[appconfig.AllowListItem]
	orders   search.OrderMap[appconfig.AllowListItemOrderField]
	rows     allowListRows
}

// NewAllowList returns the AllowListStore.
func NewAllowList(d Deps) (*AllowListStore, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AppConfigAllowList,
		Entity:    appconfig.AllowListItemType(),
		ID:        schema.AppConfigAllowListID,
		CreatedAt: schema.AppConfigAllowListCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &AllowListStore{
		std:      d.standardEnv(),
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, allowListScanner{}),
		orders: search.OrderMap[appconfig.AllowListItemOrderField]{
			appconfig.AllowListItemOrderCreatedAt: search.Col(schema.AppConfigAllowListCreatedAt),
		},
	}
	s.rows = allowListRows{s: s}
	return s, nil
}

func toAllowListItem(r sqlgen.GetAppConfigAllowListItemRow) appconfig.AllowListItem {
	return appconfig.AllowListItem{
		ID: r.ID, DefinitionID: r.DefinitionID, ScopeType: appconfig.ScopeType(r.ScopeType),
		Rank: r.Rank, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

func allowListColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AppConfigAllowListID, schema.AppConfigAllowListDefinitionID, schema.AppConfigAllowListScopeType,
		schema.AppConfigAllowListRank, schema.AppConfigAllowListCreatedAt, schema.AppConfigAllowListUpdatedAt,
	}
}

type allowListScanner struct{}

func (allowListScanner) Scan(r search.Row) (appconfig.AllowListItem, error) {
	var it appconfig.AllowListItem
	var scope string
	if err := r.Scan(&it.ID, &it.DefinitionID, &scope, &it.Rank, &it.CreatedAt, &it.UpdatedAt); err != nil {
		return appconfig.AllowListItem{}, err
	}
	it.ScopeType = appconfig.ScopeType(scope)
	return it, nil
}

// allowListRows is the allow list table as the standard operations see it: standard.Rows,
// standard.Edit and standard.Searchable.
type allowListRows struct{ s *AllowListStore }

func (allowListRows) Type() entity.Type { return appconfig.AllowListItemType() }

func (allowListRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               appconfig.AllowListItemGetOperation(),
		BulkGet:           appconfig.AllowListItemBulkGetOperation(),
		Update:            appconfig.AllowListItemUpdateOperation(),
		PartialBulkUpdate: appconfig.AllowListItemPartialBulkUpdateOperation(),
	}
}

func (allowListRows) ValidateIDs(op errcode.Operation, ids []entity.AppConfigAllowListItemID) error {
	return appconfig.ValidateBulkIDs(appconfig.AllowListItemType(), op, ids)
}

func (r allowListRows) Read(ctx context.Context, tx pgx.Tx, id entity.AppConfigAllowListItemID, op errcode.Operation) (appconfig.AllowListItem, error) {
	got, err := r.s.q.GetAppConfigAllowListItem(ctx, tx, id)
	if err != nil {
		return appconfig.AllowListItem{}, db.TranslateError(err, appconfig.AllowListItemType(), op)
	}
	return toAllowListItem(sqlgen.GetAppConfigAllowListItemRow(got)), nil
}

func (allowListRows) Updatable(appconfig.AllowListItem) error { return nil }

func (r allowListRows) UpdateRow(id entity.AppConfigAllowListItemID, in appconfig.AllowListItemUpdateInput) row.Updater[appconfig.AllowListItem] {
	return allowListUpdate{q: r.s.q, id: id, in: in}
}

func (allowListRows) SearchOp() rbac.GlobalOp { return appconfig.AllowListItemSearchOperation() }

func (r allowListRows) Searcher() *search.Searcher[appconfig.AllowListItem] { return r.s.searcher }

func (r allowListRows) SearchQuery(in appconfig.AllowListItemSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: allowListFilterCond(in.Filter), Order: order, Page: in.Page, Columns: allowListColumns(), Skip: in.Skip}, nil
}

// allowListUpdate is the row.Updater of the rank of an item.
type allowListUpdate struct {
	q  *sqlgen.Queries
	id entity.AppConfigAllowListItemID
	in appconfig.AllowListItemUpdateInput
}

func (u allowListUpdate) Update(ctx context.Context, tx pgx.Tx) (row.Updated[appconfig.AllowListItem], error) {
	rank, ok := u.in.Rank.Get()
	if !ok {
		return row.Updated[appconfig.AllowListItem]{}, nil
	}
	got, found, err := db.Optional(u.q.UpdateAppConfigAllowListItem(ctx, tx, sqlgen.UpdateAppConfigAllowListItemParams{ID: u.id, Rank: rank}))
	if err != nil {
		return row.Updated[appconfig.AllowListItem]{}, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Update)
	}
	if !found {
		return row.Updated[appconfig.AllowListItem]{}, nil
	}
	return row.Updated[appconfig.AllowListItem]{Value: toAllowListItem(sqlgen.GetAppConfigAllowListItemRow(got)), Change: row.Changed}, nil
}

func (allowListUpdate) Guards() []row.Guard { return nil }

// Get returns an item. A read records no audit entry.
func (s *AllowListStore) Get(ctx context.Context, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each item of ids; one that cannot be read or does not exist is in Failed.
func (s *AllowListStore) BulkGet(ctx context.Context, ids []entity.AppConfigAllowListItemID) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// GlobalSearch searches the items of the whole table.
func (s *AllowListStore) GlobalSearch(ctx context.Context, in appconfig.AllowListItemSearchInput) (query.Result[appconfig.AllowListItem], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// Update changes the rank of an item.
func (s *AllowListStore) Update(ctx context.Context, id entity.AppConfigAllowListItemID, in appconfig.AllowListItemUpdateInput) (appconfig.AllowListItem, error) {
	return standard.Update(ctx, s.std, s.rows, appconfig.AllowListItemUpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each item; one that fails is in Failed.
func (s *AllowListStore) PartialBulkUpdate(ctx context.Context, items []appconfig.AllowListItemUpdateItem) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Create makes an item and its permission graph node in the global scope. A definition and
// scope type that has an item is a conflict, and a definition id that does not exist is
// invalid input (the foreign key).
func (s *AllowListStore) Create(ctx context.Context, in appconfig.AllowListItemCreateInput) (appconfig.AllowListItem, error) {
	return pipeline.Write(ctx, s.std.Pipeline, allowListCreate{s: s, in: in})
}

type allowListCreate struct {
	s  *AllowListStore
	in appconfig.AllowListItemCreateInput
}

func (allowListCreate) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: appconfig.AllowListItemCreateOperation()}
}

func (w allowListCreate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appconfig.AllowListItem, error) {
	if err := w.in.Validate(); err != nil {
		return appconfig.AllowListItem{}, err
	}
	return row.Create(ctx, w.s.graph, tx, allowListCreator(w))
}

func (allowListCreate) AuditTargets(it appconfig.AllowListItem) []entity.RuntimeID {
	return []entity.RuntimeID{it.ID.Runtime()}
}

// allowListCreator is the row.EntityCreator of an item.
type allowListCreator struct {
	s  *AllowListStore
	in appconfig.AllowListItemCreateInput
}

func (c allowListCreator) Insert(ctx context.Context, tx pgx.Tx) (appconfig.AllowListItem, error) {
	got, err := c.s.q.CreateAppConfigAllowListItem(ctx, tx, sqlgen.CreateAppConfigAllowListItemParams{
		DefinitionID: c.in.DefinitionID, ScopeType: string(c.in.ScopeType), Rank: c.in.EffectiveRank(),
	})
	if err != nil {
		return appconfig.AllowListItem{}, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Create)
	}
	return toAllowListItem(sqlgen.GetAppConfigAllowListItemRow(got)), nil
}

func (allowListCreator) Target(it appconfig.AllowListItem) entity.RuntimeID { return it.ID.Runtime() }

func (c allowListCreator) CreatedIn(appconfig.AllowListItem) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (allowListCreator) Preconditions() []row.Precondition { return nil }

// Purge deletes an item with the fragments of its definition and scope type and the graph
// nodes of them, in one transaction.
func (s *AllowListStore) Purge(ctx context.Context, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error) {
	return pipeline.Write(ctx, s.std.Pipeline, allowListPurge{s: s, id: id})
}

type allowListPurge struct {
	s  *AllowListStore
	id entity.AppConfigAllowListItemID
}

func (w allowListPurge) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: appconfig.AllowListItemPurgeOperation(), ID: w.id.Runtime()}
}

func (w allowListPurge) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appconfig.AllowListItem, error) {
	return w.s.purge(ctx, tx, w.id)
}

// PartialBulkPurge purges each item of ids; one that fails is in Failed.
func (s *AllowListStore) PartialBulkPurge(ctx context.Context, ids []entity.AppConfigAllowListItemID) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error) {
	if err := s.rows.ValidateIDs(errcode.Purge, ids); err != nil {
		return query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem]{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, allowListBulkPurge{s: s, ids: ids})
}

type allowListBulkPurge struct {
	s   *AllowListStore
	ids []entity.AppConfigAllowListItemID
}

func (allowListBulkPurge) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: appconfig.AllowListItemPartialBulkPurgeOperation(), Kind: rbac.BulkEntities}
}

func (w allowListBulkPurge) Items() []entity.AppConfigAllowListItemID { return w.ids }

func (allowListBulkPurge) Targets(id entity.AppConfigAllowListItemID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w allowListBulkPurge) Write(ctx context.Context, tx pgx.Tx, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error) {
	return w.s.purge(ctx, tx, id)
}

func (s *AllowListStore) purge(ctx context.Context, tx pgx.Tx, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error) {
	cur, err := s.rows.Read(ctx, tx, id, errcode.Purge)
	if err != nil {
		return appconfig.AllowListItem{}, err
	}
	deleted, err := row.Purge(ctx, s.graph, tx, allowListPurger{s: s, id: id})
	if err != nil {
		return appconfig.AllowListItem{}, err
	}
	if !deleted {
		return appconfig.AllowListItem{}, errcode.NewEntity(appconfig.AllowListItemType(), errcode.Purge, errcode.NotFound).WithMsg("the row is already deleted")
	}
	return cur, nil
}

// allowListPurger is the row.Purger of an item. It deletes the fragments first, with their
// graph nodes.
type allowListPurger struct {
	s  *AllowListStore
	id entity.AppConfigAllowListItemID
}

func (p allowListPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	fragments, err := p.s.q.DeleteAppConfigFragmentsOfAllowListItem(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Purge)
	}
	for _, f := range fragments {
		if err := p.s.graph.Teardown(ctx, tx, f.Runtime()); err != nil {
			return false, err
		}
	}
	n, err := p.s.q.DeleteAppConfigAllowListItem(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Purge)
	}
	return n > 0, nil
}

func (p allowListPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (allowListPurger) Guards() []row.Guard { return nil }

func (allowListPurger) Conflicts() []row.Conflict { return nil }
