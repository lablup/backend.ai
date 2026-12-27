package devicemodelstore

import (
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func (s *Store) searchQuery(in devicemodel.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filters.Cond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// newFilters declares the filter of the device models.
func newFilters() search.FilterSpec[devicemodel.Filter] {
	type F = devicemodel.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.DeviceModelsID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.DeviceModelsDisplayName, func(f F) *query.StringFilter { return f.DisplayName }),
			search.NullableStringField(schema.DeviceModelsVendor, func(f F) *query.StringFilter { return f.Vendor }),
			search.NullableStringField(schema.DeviceModelsGeneration, func(f F) *query.StringFilter { return f.Generation }),
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeviceModelsID, schema.DeviceModelsVendor, schema.DeviceModelsDisplayName,
		schema.DeviceModelsGeneration, schema.DeviceModelsMemory, schema.DeviceModelsCreatedAt,
		schema.DeviceModelsUpdatedAt,
	}
}
