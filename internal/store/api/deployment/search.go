package deploymentstore

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f deployment.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DeploymentsName, *f.Name))
	}
	if f.DomainID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsDomainID, *f.DomainID))
	}
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsProjectID, *f.ProjectID))
	}
	if f.ResourceGroupID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsResourceGroupID, *f.ResourceGroupID))
	}
	if f.CreatorID != nil {
		cs = append(cs, nullableUUIDCond(schema.DeploymentsCreatorID, *f.CreatorID))
	}
	if f.OwnerID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsOwnerID, *f.OwnerID))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.DeploymentsDesiredState, f.DesiredState))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DeploymentsState, f.State))
	}
	if f.Strategy != nil {
		cs = append(cs, search.Match(schema.DeploymentsStrategy, *f.Strategy))
	}
	if f.OpenToPublic != nil {
		cs = append(cs, search.Eq(schema.DeploymentsOpenToPublic, *f.OpenToPublic))
	}
	if f.URL != nil {
		cs = append(cs, nullableMatch(schema.DeploymentsURL, *f.URL))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsUpdatedAt, *f.UpdatedAt))
	}
	if f.TerminatedAt != nil {
		cs = append(cs, nullableTime(schema.DeploymentsTerminatedAt, *f.TerminatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []deployment.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on a NOT NULL column into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(enumAnyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// present is c on the rows whose col is not NULL. A comparison with NULL is not true, so a
// negation of it would drop the NULL rows: a negation of present(c) matches them.
func present[T any](col schema.Col[T], c search.Cond) search.Cond {
	return search.And(search.Not(search.IsNull(col)), c)
}

// nullableUUIDCond is uuidCond for a nullable column: a negative operator matches the rows
// with NULL.
func nullableUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, present(col, search.Eq(col, id(*f.Equals))))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(present(col, search.Eq(col, id(*f.NotEquals)))))
	}
	if f.In != nil {
		cs = append(cs, present(col, search.Or(nullableUUIDConds(col, f.In)...)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(present(col, search.Or(nullableUUIDConds(col, f.NotIn)...))))
	}
	return search.And(cs...)
}

func nullableUUIDConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, v := range ids {
		out[i] = search.Eq(col, entity.NewID[K](v))
	}
	return out
}

// nullableTime is search.Time for a nullable column: a not-equals matches the rows with NULL.
func nullableTime(col schema.Col[time.Time], f query.TimeFilter) search.Cond {
	if f == (query.TimeFilter{}) {
		return search.Time(col, f)
	}
	var cs []search.Cond
	if f.Before != nil || f.After != nil || f.Equals != nil {
		cs = append(cs, present(col, search.Time(col, query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals})))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(present(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}))))
	}
	return search.And(cs...)
}

// nullableMatch is search.Match for a nullable column: a negative operator matches the rows
// with NULL.
func nullableMatch(col schema.Col[string], f query.StringFilter) search.Cond {
	if f == (query.StringFilter{}) {
		return search.Match(col, f)
	}
	pos, neg := splitStringFilter(f)
	var cs []search.Cond
	if pos != (query.StringFilter{}) {
		cs = append(cs, present(col, search.Match(col, pos)))
	}
	for _, n := range neg {
		cs = append(cs, search.Not(present(col, search.Match(col, n))))
	}
	return search.And(cs...)
}

// splitStringFilter returns the positive operators of f as one filter and each negative
// operator as a filter of the positive operator it negates.
func splitStringFilter(f query.StringFilter) (query.StringFilter, []query.StringFilter) {
	pos := query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
	}
	var neg []query.StringFilter
	add := func(n query.StringFilter) { neg = append(neg, n) }
	if f.NotEquals != nil {
		add(query.StringFilter{Equals: f.NotEquals})
	}
	if f.NotContains != nil {
		add(query.StringFilter{Contains: f.NotContains})
	}
	if f.NotStartsWith != nil {
		add(query.StringFilter{StartsWith: f.NotStartsWith})
	}
	if f.NotEndsWith != nil {
		add(query.StringFilter{EndsWith: f.NotEndsWith})
	}
	if f.INotEquals != nil {
		add(query.StringFilter{IEquals: f.INotEquals})
	}
	if f.INotContains != nil {
		add(query.StringFilter{IContains: f.INotContains})
	}
	if f.INotStartsWith != nil {
		add(query.StringFilter{IStartsWith: f.INotStartsWith})
	}
	if f.INotEndsWith != nil {
		add(query.StringFilter{IEndsWith: f.INotEndsWith})
	}
	return pos, neg
}
