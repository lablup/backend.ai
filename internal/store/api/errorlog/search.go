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
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.FieldID != nil {
		add(rawUUIDCond(*f.FieldID))
	}
	if f.UserID != nil {
		add(userCond(*f.UserID))
	}
	if f.Severity != nil {
		add(severityCond(*f.Severity))
	}
	if f.Source != nil {
		add(search.Match(schema.ErrorLogsSource, *f.Source))
	}
	if f.IsCleared != nil {
		add(search.Eq(schema.ErrorLogsIsCleared, *f.IsCleared))
	}
	if s := f.RequestStatus; s != nil {
		if s.Equals != nil {
			add(search.Eq(schema.ErrorLogsRequestStatus, *s.Equals))
		}
		if s.NotEquals != nil {
			add(search.Or(search.Not(search.Eq(schema.ErrorLogsRequestStatus, *s.NotEquals)), search.IsNull(schema.ErrorLogsRequestStatus)))
		}
	}
	if f.CreatedAt != nil {
		add(search.Time(schema.ErrorLogsCreatedAt, *f.CreatedAt))
	}
	for _, n := range []struct {
		list []errorlog.Filter
		join func(...search.Cond) search.Cond
		not  bool
	}{{f.And, search.And, false}, {f.Or, search.Or, false}, {f.Not, search.Or, true}} {
		if len(n.list) == 0 {
			continue
		}
		conds := make([]search.Cond, len(n.list))
		for i, c := range n.list {
			var err error
			if conds[i], err = filterCond(c); err != nil {
				return search.Cond{}, err
			}
		}
		c := n.join(conds...)
		if n.not {
			c = search.Not(c)
		}
		add(c)
	}
	return search.And(cs...), nil
}

func rawUUIDCond(f query.UUIDFilter) search.Cond {
	col := schema.ErrorLogsID
	eq := func(id uuid.UUID) search.Cond { return search.Eq(col, id) }
	return uuidFilter(f, eq, nil)
}

func userCond(f query.UUIDFilter) search.Cond {
	eq := func(id uuid.UUID) search.Cond {
		return search.Eq(schema.ErrorLogsUserID, entity.NewID[entity.UserKind](id))
	}
	null := search.IsNull(schema.ErrorLogsUserID)
	return uuidFilter(f, eq, &null)
}

// uuidFilter turns a filter into a condition. A negation of a nullable column (null is set)
// also matches the rows with NULL.
func uuidFilter(f query.UUIDFilter, eq func(uuid.UUID) search.Cond, null *search.Cond) search.Cond {
	not := func(c search.Cond) search.Cond {
		if null == nil {
			return search.Not(c)
		}
		return search.Or(search.Not(c), *null)
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = eq(id)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

func severityCond(f query.EnumFilter[errorlog.Severity]) search.Cond {
	eq := func(v errorlog.Severity) search.Cond { return search.Eq(schema.ErrorLogsSeverity, string(v)) }
	anyOf := func(vs []errorlog.Severity) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}
