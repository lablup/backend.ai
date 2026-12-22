package userstore

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the users of the whole table (superadmin). A filter with no state
// condition, nested ones included, returns the ready users only. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094). A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in user.SearchInput) (query.Result[user.User], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f user.Filter) search.Cond {
	return s.withDefaultStateLimited(f, relationLimits{})
}

// withDefaultStateLimited is withDefaultState with the relation conditions of the filter
// limited to the related rows the acting user may read.
func (s *Store) withDefaultStateLimited(f user.Filter, lim relationLimits) search.Cond {
	where := s.filterCondLimited(f, lim)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.UsersState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f user.Filter) search.Cond {
	return s.filterCondLimited(f, relationLimits{})
}

// filterCondLimited is filterCond with the relation conditions limited to the related rows
// lim keeps.
func (s *Store) filterCondLimited(f user.Filter, lim relationLimits) search.Cond {
	var cs []search.Cond
	for _, m := range []struct {
		col      schema.Col[string]
		f        *query.StringFilter
		nullable bool
	}{
		{schema.UsersUsername, f.Username, false}, {schema.UsersEmail, f.Email, false}, {schema.UsersFullName, f.FullName, true},
		{schema.UsersDescription, f.Description, true}, {schema.UsersIntegrationName, f.IntegrationName, true},
	} {
		if m.f == nil {
			continue
		}
		if m.nullable {
			cs = append(cs, search.MatchNullable(m.col, *m.f))
		} else {
			cs = append(cs, search.Match(m.col, *m.f))
		}
	}
	cs = append(cs, uuidConds(schema.UsersID, f.EntityID, false)...)
	cs = append(cs, uuidConds(schema.UsersDomainID, f.DomainID, false)...)
	cs = append(cs, uuidConds(schema.UsersResourcePolicyID, f.ResourcePolicyID, false)...)
	cs = append(cs, uuidConds(schema.UsersStoragePolicyID, f.StoragePolicyID, false)...)
	cs = append(cs, uuidConds(schema.UsersStorageProfileID, f.StorageProfileID, true)...)
	cs = append(cs, uuidConds(schema.UsersSessionProfileID, f.SessionProfileID, true)...)
	if f.Role != nil {
		cs = append(cs, enumCond(schema.UsersRole, f.Role, false))
	}
	if f.IsActive != nil {
		cs = append(cs, search.Eq(schema.UsersIsActive, *f.IsActive))
	}
	if f.EmailVerified != nil {
		cs = append(cs, search.Eq(schema.UsersEmailVerified, *f.EmailVerified))
	}
	if f.NeedPasswordChange != nil {
		cs = append(cs, search.Eq(schema.UsersNeedPasswordChange, *f.NeedPasswordChange))
	}
	if f.TOTPActivated != nil {
		cs = append(cs, search.Eq(schema.UsersTotpActivated, *f.TOTPActivated))
	}
	if f.TOTPActivatedAt != nil {
		cs = append(cs, search.TimeNullable(schema.UsersTotpActivatedAt, *f.TOTPActivatedAt))
	}
	if f.ContainerUID != nil {
		cs = append(cs, search.IntNullable(schema.UsersContainerUid, *f.ContainerUID))
	}
	if f.ContainerMainGid != nil {
		cs = append(cs, search.IntNullable(schema.UsersContainerMainGid, *f.ContainerMainGid))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.UsersState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.UsersDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.UsersCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.UsersUpdatedAt, *f.UpdatedAt))
	}
	if f.Domain != nil {
		cs = append(cs, domainRelation(lim).Cond(*f.Domain))
	}
	if f.Projects != nil {
		cs = append(cs, projectsRelation(lim).Cond(*f.Projects))
	}
	if f.Roles != nil {
		cs = append(cs, rolesRelation(lim).Cond(*f.Roles))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(user.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And, lim)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or, lim)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not, lim)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []user.Filter, lim relationLimits) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCondLimited(f, lim)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too, as NULL is not any value.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

// uuidConds turns a UUID filter on the id column col into conditions. A nil filter has none. A
// column that may be NULL matches the not operators on its NULL rows too.
func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], f *query.UUIDFilter, nullable bool) []search.Cond {
	if f == nil {
		return nil
	}
	id := entity.NewID[K]
	ids := func(vs []uuid.UUID) []entity.ID[K] {
		out := make([]entity.ID[K], len(vs))
		for i, v := range vs {
			out[i] = id(v)
		}
		return out
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(col, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, not(search.In(col, ids(f.NotIn))))
	}
	return cs
}
