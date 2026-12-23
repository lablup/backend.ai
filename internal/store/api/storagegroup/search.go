package storagegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in storagegroup.SearchInput) (query.Result[storagegroup.StorageGroup], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

func (s *Store) searchQuery(in storagegroup.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filters.Cond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// newFilters declares the column of each field of the filter.
func newFilters() search.FilterSpec[storagegroup.Filter] {
	type F = storagegroup.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.StorageGroupsID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.StorageGroupsName, func(f F) *query.StringFilter { return f.Name }),
			search.TimeField(schema.StorageGroupsCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			search.LabelsField(storagegroup.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
		},
		Nested: func(f F) search.Nested[F] { return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not} },
	}
}

// GlobalAggregate counts the storage groups of the whole table that match the filter (a
// superadmin or a monitor, the gate of GlobalSearch), so the count is the total of a search
// with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in storagegroup.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in storagegroup.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagegroup.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: r.s.filters.Cond(r.in.Filter)})
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StorageGroupsID, schema.StorageGroupsName, schema.StorageGroupsCreatedAt, schema.StorageGroupsUpdatedAt,
	}
}

// scanner reads a row of storage_groups.
type scanner struct{}

func (scanner) Scan(r search.Row) (storagegroup.StorageGroup, error) {
	var v storagegroup.StorageGroup
	if err := r.Scan(&v.ID, &v.Name, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return storagegroup.StorageGroup{}, err
	}
	return v, nil
}
