package errorlogstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterCond(f errorlog.Filter) (search.Cond, error) {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, valueCond(schema.ErrorLogsID, uuidValues(*f.FieldID), false))
	}
	if f.UserID != nil {
		cs = append(cs, valueCond(schema.ErrorLogsUserID, userValues(*f.UserID), true))
	}
	if f.Severity != nil {
		cs = append(cs, valueCond(schema.ErrorLogsSeverity, severityValues(*f.Severity), false))
	}
	if f.Source != nil {
		cs = append(cs, search.Match(schema.ErrorLogsSource, *f.Source))
	}
	if f.IsCleared != nil {
		cs = append(cs, search.Eq(schema.ErrorLogsIsCleared, *f.IsCleared))
	}
	if f.RequestStatus != nil {
		cs = append(cs, requestStatusCond(*f.RequestStatus))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ErrorLogsCreatedAt, *f.CreatedAt))
	}
	if len(f.And) > 0 {
		conds, err := filterConds(f.And)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.And(conds...))
	}
	if len(f.Or) > 0 {
		conds, err := filterConds(f.Or)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Or(conds...))
	}
	if len(f.Not) > 0 {
		conds, err := filterConds(f.Not)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Not(search.Or(conds...)))
	}
	return search.And(cs...), nil
}

func filterConds(fs []errorlog.Filter) ([]search.Cond, error) {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		var err error
		if out[i], err = filterCond(f); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// values are the operators of a filter on a column of type T.
type values[T comparable] struct {
	equals, notEquals *T
	in, notIn         []T
}

func uuidValues(f query.UUIDFilter) values[uuid.UUID] {
	return values[uuid.UUID]{equals: f.Equals, notEquals: f.NotEquals, in: f.In, notIn: f.NotIn}
}

func userValues(f query.UUIDFilter) values[entity.UserID] {
	var v values[entity.UserID]
	if f.Equals != nil {
		id := entity.NewID[entity.UserKind](*f.Equals)
		v.equals = &id
	}
	if f.NotEquals != nil {
		id := entity.NewID[entity.UserKind](*f.NotEquals)
		v.notEquals = &id
	}
	for _, id := range f.In {
		v.in = append(v.in, entity.NewID[entity.UserKind](id))
	}
	for _, id := range f.NotIn {
		v.notIn = append(v.notIn, entity.NewID[entity.UserKind](id))
	}
	return v
}

func severityValues(f query.EnumFilter[errorlog.Severity]) values[string] {
	var v values[string]
	if f.Equals != nil {
		s := string(*f.Equals)
		v.equals = &s
	}
	if f.NotEquals != nil {
		s := string(*f.NotEquals)
		v.notEquals = &s
	}
	for _, s := range f.In {
		v.in = append(v.in, string(s))
	}
	for _, s := range f.NotIn {
		v.notIn = append(v.notIn, string(s))
	}
	return v
}

// valueCond turns the operators of v into a condition on col. With nullable set, a negation
// also matches the rows with NULL.
func valueCond[T comparable](col schema.Col[T], v values[T], nullable bool) search.Cond {
	var cs []search.Cond
	if v.equals != nil {
		cs = append(cs, search.Eq(col, *v.equals))
	}
	if v.notEquals != nil {
		cs = append(cs, negated(search.Eq(col, *v.notEquals), col, nullable))
	}
	if v.in != nil {
		cs = append(cs, search.Or(eqs(col, v.in)...))
	}
	if v.notIn != nil {
		cs = append(cs, negated(search.Or(eqs(col, v.notIn)...), col, nullable))
	}
	return search.And(cs...)
}

func eqs[T comparable](col schema.Col[T], vs []T) []search.Cond {
	out := make([]search.Cond, len(vs))
	for i, v := range vs {
		out[i] = search.Eq(col, v)
	}
	return out
}

func negated[T comparable](c search.Cond, col schema.Col[T], nullable bool) search.Cond {
	if nullable {
		return search.Or(search.Not(c), search.IsNull(col))
	}
	return search.Not(c)
}

// requestStatusCond turns the filter on the request status into a condition. The column may be
// NULL, so a not operator matches the NULL rows too. An empty filter is an invalid condition.
func requestStatusCond(f query.IntFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("requestStatus with an empty filter")
	}
	col := schema.ErrorLogsRequestStatus
	pos := f
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Int(col, query.IntFilter{Equals: f.NotEquals})))
		pos.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Int(col, query.IntFilter{In: f.NotIn})))
		pos.NotIn = nil
	}
	if !pos.IsEmpty() {
		cs = append([]search.Cond{search.Int(col, pos)}, cs...)
	}
	return search.And(cs...)
}
