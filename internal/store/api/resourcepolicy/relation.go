package resourcepolicystore

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// policyRelation registers a to-many relation of the resource policy: the rows of a table whose
// foreign key column join is the id of the policy. The condition of one related row adds no
// default state: a row of any state counts.
func policyRelation[F any](cond func(F) search.Cond, join schema.Col[entity.ResourcePolicyID]) search.Relation[F] {
	return search.NewRelation(cond, search.Link{Child: join, Parent: schema.ResourcePoliciesID})
}

// userCond turns a filter on the users of a policy into a condition on the columns of users.
func userCond(f resourcepolicy.UserFilter) search.Cond {
	var cs []search.Cond
	for _, m := range []struct {
		col      schema.Col[string]
		f        *query.StringFilter
		nullable bool
	}{
		{schema.UsersUsername, f.Username, false}, {schema.UsersEmail, f.Email, false}, {schema.UsersFullName, f.FullName, true},
		{schema.UsersDescription, f.Description, true}, {schema.UsersIntegrationName, f.IntegrationName, true},
	} {
		cs = append(cs, stringCond(m.col, m.f, m.nullable)...)
	}
	cs = append(cs, relUUIDConds(schema.UsersID, f.EntityID, false)...)
	cs = append(cs, relUUIDConds(schema.UsersDomainID, f.DomainID, false)...)
	cs = append(cs, relUUIDConds(schema.UsersResourcePolicyID, f.ResourcePolicyID, false)...)
	cs = append(cs, relUUIDConds(schema.UsersStoragePolicyID, f.StoragePolicyID, false)...)
	cs = append(cs, relUUIDConds(schema.UsersStorageProfileID, f.StorageProfileID, true)...)
	cs = append(cs, relUUIDConds(schema.UsersSessionProfileID, f.SessionProfileID, true)...)
	if f.Role != nil {
		cs = append(cs, relEnumCond(schema.UsersRole, f.Role, false))
	}
	if f.State != nil {
		cs = append(cs, relEnumCond(schema.UsersState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, relEnumCond(schema.UsersDesiredState, f.DesiredState, true))
	}
	if f.IsActive != nil {
		cs = append(cs, search.Eq(schema.UsersIsActive, *f.IsActive))
	}
	if f.EmailVerified != nil {
		cs = append(cs, search.Eq(schema.UsersEmailVerified, *f.EmailVerified))
	}
	cs = append(cs, timeConds(schema.UsersCreatedAt, f.CreatedAt)...)
	cs = append(cs, timeConds(schema.UsersUpdatedAt, f.UpdatedAt)...)
	return search.And(cs...)
}

// projectCond turns a filter on the projects of a policy into a condition on the columns of projects.
func projectCond(f resourcepolicy.ProjectFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, stringCond(schema.ProjectsName, f.Name, false)...)
	cs = append(cs, stringCond(schema.ProjectsDescription, f.Description, true)...)
	cs = append(cs, stringCond(schema.ProjectsIntegrationName, f.IntegrationName, true)...)
	cs = append(cs, relUUIDConds(schema.ProjectsID, f.EntityID, false)...)
	cs = append(cs, relUUIDConds(schema.ProjectsDomainID, f.DomainID, false)...)
	cs = append(cs, relUUIDConds(schema.ProjectsResourcePolicyID, f.ResourcePolicyID, true)...)
	cs = append(cs, relUUIDConds(schema.ProjectsStoragePolicyID, f.StoragePolicyID, true)...)
	cs = append(cs, relUUIDConds(schema.ProjectsStorageProfileID, f.StorageProfileID, true)...)
	cs = append(cs, relUUIDConds(schema.ProjectsSessionProfileID, f.SessionProfileID, true)...)
	cs = append(cs, relUUIDConds(schema.ProjectsCreatorID, f.CreatorID, true)...)
	if f.Type != nil {
		cs = append(cs, relEnumCond(schema.ProjectsType, f.Type, false))
	}
	if f.State != nil {
		cs = append(cs, relEnumCond(schema.ProjectsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, relEnumCond(schema.ProjectsDesiredState, f.DesiredState, true))
	}
	cs = append(cs, timeConds(schema.ProjectsCreatedAt, f.CreatedAt)...)
	cs = append(cs, timeConds(schema.ProjectsUpdatedAt, f.UpdatedAt)...)
	return search.And(cs...)
}

// domainCond turns a filter on the domains of a policy into a condition on the columns of domains.
func domainCond(f resourcepolicy.DomainFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, stringCond(schema.DomainsName, f.Name, false)...)
	cs = append(cs, stringCond(schema.DomainsDescription, f.Description, false)...)
	cs = append(cs, relUUIDConds(schema.DomainsID, f.EntityID, false)...)
	if f.State != nil {
		cs = append(cs, relEnumCond(schema.DomainsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, relEnumCond(schema.DomainsDesiredState, f.DesiredState, true))
	}
	cs = append(cs, timeConds(schema.DomainsCreatedAt, f.CreatedAt)...)
	cs = append(cs, timeConds(schema.DomainsUpdatedAt, f.UpdatedAt)...)
	return search.And(cs...)
}

// stringCond turns a string filter on col into conditions. A nil filter has none. A column that
// may be NULL matches the not operators on its NULL rows too.
func stringCond[T ~string](col schema.Col[T], f *query.StringFilter, nullable bool) []search.Cond {
	switch {
	case f == nil:
		return nil
	case nullable:
		return []search.Cond{search.MatchNullable(col, *f)}
	}
	return []search.Cond{search.Match(col, *f)}
}

// timeConds turns a time filter on col into conditions. A nil filter has none.
func timeConds(col schema.Col[time.Time], f *query.TimeFilter) []search.Cond {
	if f == nil {
		return nil
	}
	return []search.Cond{search.Time(col, *f)}
}

// relEnumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too, as NULL is not any value.
func relEnumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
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

// relUUIDConds turns a UUID filter on the typed id column col into conditions. A nil filter has
// none. A column that may be NULL matches the not operators on its NULL rows too.
func relUUIDConds[K entity.Kind](col schema.Col[entity.ID[K]], f *query.UUIDFilter, nullable bool) []search.Cond {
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
