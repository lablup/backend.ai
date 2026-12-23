package idlecheckerstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in idlechecker.SearchInput) (query.Result[idlechecker.IdleChecker], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

func (s *Store) searchQuery(in idlechecker.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filters.Cond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// newFilters declares the filter of the idle checkers.
func newFilters() search.FilterSpec[idlechecker.Filter] {
	type F = idlechecker.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.IdleCheckersID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.IdleCheckersName, func(f F) *query.StringFilter { return f.Name }),
			search.StringField(schema.IdleCheckersType, func(f F) *query.StringFilter { return f.Type }),
			search.TimeField(schema.IdleCheckersCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			search.TimeField(schema.IdleCheckersUpdatedAt, func(f F) *query.TimeFilter { return f.UpdatedAt }),
			search.LabelsField(idlechecker.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.IdleCheckersID, schema.IdleCheckersName, schema.IdleCheckersDescription, schema.IdleCheckersType,
		schema.IdleCheckersSettings, schema.IdleCheckersMetricPresetID, schema.IdleCheckersTargetSessionTypes,
		schema.IdleCheckersInitialGracePeriodSeconds, schema.IdleCheckersCreatedAt, schema.IdleCheckersUpdatedAt,
	}
}

// scanner reads a row of idle_checkers.
type scanner struct{}

func (scanner) Scan(r search.Row) (idlechecker.IdleChecker, error) {
	var v idlechecker.IdleChecker
	var raw []byte
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.Type, &raw, &v.MetricPresetID, &v.TargetSessionTypes,
		&v.InitialGracePeriodSeconds, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return idlechecker.IdleChecker{}, err
	}
	settings, err := entityext.NewSettings(raw)
	if err != nil {
		return idlechecker.IdleChecker{}, errcode.NewEntity(idlechecker.Type(), errcode.Search, errcode.Internal).Wrap(err)
	}
	v.Settings = settings
	if v.TargetSessionTypes == nil {
		v.TargetSessionTypes = []string{}
	}
	return v, nil
}
