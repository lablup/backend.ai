package sessiontemplatestore

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the templates of the whole table (superadmin). It returns the ready
// templates unless the filter has a condition on the state. It reads from the standby when the
// standby replayed the write positions of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState is the condition of the filter, with the ready state when the filter
// names none.
func withDefaultState(f sessiontemplate.Filter) search.Cond {
	where := filterCond(f)
	if hasState(f) {
		return where
	}
	return search.And(where, search.Eq(schema.SessionTemplatesState, string(lifecycle.StateReady)))
}

// hasState reports whether the filter, or a filter it nests, has a condition on the state.
func hasState(f sessiontemplate.Filter) bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]sessiontemplate.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasState(n) {
				return true
			}
		}
	}
	return false
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f sessiontemplate.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.SessionTemplatesName, *f.Name))
	}
	if f.SessionType != nil {
		cs = append(cs, search.Match(schema.SessionTemplatesSessionType, *f.SessionType))
	}
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesProjectID, *f.ProjectID))
	}
	if f.UserID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesUserID, *f.UserID))
	}
	if f.State != nil {
		cs = append(cs, stateCond(*f.State))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SessionTemplatesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.SessionTemplatesUpdatedAt, *f.UpdatedAt))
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

func filterConds(fs []sessiontemplate.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

func stateCond(f query.EnumFilter[lifecycle.State]) search.Cond {
	var cs []search.Cond
	col := schema.SessionTemplatesState
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(stateConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(stateConds(f.NotIn)...)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func stateConds(vs []lifecycle.State) []search.Cond {
	out := make([]search.Cond, len(vs))
	for i, v := range vs {
		out[i] = search.Eq(schema.SessionTemplatesState, string(v))
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[K](*f.NotEquals))))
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
