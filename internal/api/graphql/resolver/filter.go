package resolver

import (
	"strings"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The functions of this file turn the filter inputs every entity shares into the filters of
// package query. A nil input is a nil filter.

func orderDirection(d gen.OrderDirection) query.Direction {
	if d == gen.OrderDirectionDesc {
		return query.Desc
	}
	return query.Asc
}

// enumFilter converts the operators of a generated enum filter to the filter of the
// domain type D, whose values are the lower case of the GraphQL values.
func enumFilter[G, D ~string](equals, notEquals *G, in, notIn []G) *query.EnumFilter[D] {
	value := func(v G) D { return D(strings.ToLower(string(v))) }
	values := func(vs []G) []D {
		out := make([]D, len(vs))
		for i, v := range vs {
			out[i] = value(v)
		}
		return out
	}
	out := &query.EnumFilter[D]{}
	if equals != nil {
		v := value(*equals)
		out.Equals = &v
	}
	if notEquals != nil {
		v := value(*notEquals)
		out.NotEquals = &v
	}
	if in != nil {
		out.In = values(in)
	}
	if notIn != nil {
		out.NotIn = values(notIn)
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

func stringFilter(f *gen.StringFilter) *query.StringFilter {
	if f == nil {
		return nil
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
		In: f.In, NotIn: f.NotIn, IIn: f.IIn, INotIn: f.INotIn,
	}
}

func intFilter(f *gen.IntFilter) *query.IntFilter {
	if f == nil {
		return nil
	}
	return &query.IntFilter{
		Equals: int64Ptr(f.Equals), NotEquals: int64Ptr(f.NotEquals),
		GreaterThan: int64Ptr(f.GreaterThan), GreaterThanOrEqual: int64Ptr(f.GreaterThanOrEqual),
		LessThan: int64Ptr(f.LessThan), LessThanOrEqual: int64Ptr(f.LessThanOrEqual),
	}
}

func int64Ptr(v *int) *int64 {
	if v == nil {
		return nil
	}
	out := int64(*v)
	return &out
}

func bigIntFilter(f *gen.BigIntFilter) *query.IntFilter {
	if f == nil {
		return nil
	}
	return &query.IntFilter{
		Equals: f.Equals, NotEquals: f.NotEquals, GreaterThan: f.GreaterThan, GreaterThanOrEqual: f.GreaterThanOrEqual,
		LessThan: f.LessThan, LessThanOrEqual: f.LessThanOrEqual,
	}
}

func decimalFilter(f *gen.DecimalFilter) *query.DecimalFilter {
	if f == nil {
		return nil
	}
	return &query.DecimalFilter{
		Equals: decimalPtr(f.Equals), NotEquals: decimalPtr(f.NotEquals),
		GreaterThan: decimalPtr(f.GreaterThan), GreaterThanOrEqual: decimalPtr(f.GreaterThanOrEqual),
		LessThan: decimalPtr(f.LessThan), LessThanOrEqual: decimalPtr(f.LessThanOrEqual),
	}
}

func decimalPtr(v *scalar.Decimal) *query.Decimal {
	if v == nil {
		return nil
	}
	out := query.Decimal(*v)
	return &out
}

func entityLabelFilter(f *gen.EntityLabelFilter) *query.EntityLabelFilter {
	if f == nil {
		return nil
	}
	return &query.EntityLabelFilter{
		Key: stringFilter(f.Key), Value: stringFilter(f.Value), EntityType: stringFilter(f.EntityType),
		EntityID: uuidFilter(f.EntityID), FieldID: uuidFilter(f.FieldID),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
}

// entityLabelRelationFilter converts the labels filter of an entity search.
func entityLabelRelationFilter(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return &query.EntityLabelRelationFilter{
		Some: entityLabelFilter(f.Some), Every: entityLabelFilter(f.Every), None: entityLabelFilter(f.None),
		Exists: f.Exists,
	}
}
