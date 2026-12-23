package datasourcestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sourceRows is the data_sources table as the standard operations see it: standard.Rows,
// standard.Immediate, standard.Edit and
// standard.Searchable.
type sourceRows struct {
	s        *Store
	spec     *search.Spec
	searcher *search.Searcher[datasource.DataSource]
	orders   search.OrderMap[datasource.OrderField]
}

func newSourceRows(s *Store) (sourceRows, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.DataSources,
		Entity:    datasource.Type(),
		ID:        schema.DataSourcesID,
		CreatedAt: schema.DataSourcesCreatedAt,
	})
	if err != nil {
		return sourceRows{}, err
	}
	return sourceRows{s: s, spec: spec, searcher: search.New(spec, sourceScanner{}), orders: sourceOrders()}, nil
}

// sourceOrders are the order keys of data_sources.
func sourceOrders() search.OrderMap[datasource.OrderField] {
	return search.OrderMap[datasource.OrderField]{
		datasource.OrderCreatedAt: search.Col(schema.DataSourcesCreatedAt),
		datasource.OrderUpdatedAt: search.Col(schema.DataSourcesUpdatedAt),
		datasource.OrderName:      search.Col(schema.DataSourcesName),
	}
}

// sourceColumns are the columns sourceScanner reads, in order. The secret is not one of them.
func sourceColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DataSourcesID, schema.DataSourcesName, schema.DataSourcesSignal, schema.DataSourcesKind,
		schema.DataSourcesConfig, schema.DataSourcesIsDefault, schema.DataSourcesCreatedAt, schema.DataSourcesUpdatedAt,
	}
}

// sourceScanner reads a row of data_sources. HasSecret is set by Fill.
type sourceScanner struct{}

func (sourceScanner) Scan(r search.Row) (datasource.DataSource, error) {
	var v datasource.DataSource
	var signal string
	if err := r.Scan(&v.ID, &v.Name, &signal, &v.Kind, &v.Config, &v.IsDefault, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return datasource.DataSource{}, err
	}
	v.Signal = datasource.Signal(signal)
	return v, nil
}

func (sourceRows) Type() entity.Type { return datasource.Type() }

func (sourceRows) Ops() standard.Ops {
	return standard.Ops{
		Get:     datasource.GetOperation(),
		Update:  datasource.UpdateOperation(),
		Purge:   datasource.PurgeOperation(),
		BulkGet: datasource.BulkGetOperation(),
	}
}

func (sourceRows) ValidateIDs(op errcode.Operation, ids []datasourceentity.DataSourceID) error {
	return datasource.ValidateIDs(op, ids)
}

func (r sourceRows) Read(ctx context.Context, tx pgx.Tx, id datasourceentity.DataSourceID, op errcode.Operation) (datasource.DataSource, error) {
	got, err := r.s.q.GetDataSource(ctx, tx, id)
	if err != nil {
		return datasource.DataSource{}, translate(err, op)
	}
	return toSource(got), nil
}

// Lock reads the data source of id and holds its lock until the end of the transaction.
func (r sourceRows) Lock(ctx context.Context, tx pgx.Tx, id datasourceentity.DataSourceID, op errcode.Operation) (datasource.DataSource, error) {
	if _, err := r.s.q.LockDataSourceForPurge(ctx, tx, id); err != nil {
		return datasource.DataSource{}, translate(err, op)
	}
	return r.Read(ctx, tx, id, op)
}

func (r sourceRows) PurgeRow(id datasourceentity.DataSourceID) row.Purger {
	return purgeSpec{s: r.s, id: id}
}

func (sourceRows) Updatable(datasource.DataSource) error { return nil }

func (r sourceRows) UpdateRow(id datasourceentity.DataSourceID, in datasource.UpdateInput) row.Updater[datasource.DataSource] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (sourceRows) SearchOp() rbac.GlobalOp { return datasource.SearchOperation() }

func (r sourceRows) Searcher() *search.Searcher[datasource.DataSource] { return r.searcher }

func (r sourceRows) SearchQuery(in datasource.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.spec, r.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: sourceFilterCond(in.Filter), Order: order, Page: in.Page, Columns: sourceColumns(), Skip: in.Skip}, nil
}

// Fill sets HasSecret of the data sources of a page with one statement.
func (r sourceRows) Fill(ctx context.Context, tx pgx.Tx, items []datasource.DataSource) error {
	ids := make([]datasourceentity.DataSourceID, len(items))
	for i, v := range items {
		ids[i] = v.ID
	}
	found, err := r.s.q.ListDataSourcesWithSecret(ctx, tx, uuids(ids))
	if err != nil {
		return translate(err, errcode.Search)
	}
	has := make(map[datasourceentity.DataSourceID]bool, len(found))
	for _, id := range found {
		has[id] = true
	}
	for i := range items {
		items[i].HasSecret = has[items[i].ID]
	}
	return nil
}
