package userstore

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// domainRelation is the relation of a user to its domain, a to-one relation.
func domainRelation() search.Relation[user.DomainFilter] {
	return search.NewRelation(domainCond, search.Link{Child: schema.DomainsID, Parent: schema.UsersDomainID})
}

// projectsRelation is the relation of a user to its projects: the node of the user, the
// memberships that hold it and the node of each project, then the project.
func projectsRelation() search.Relation[user.ProjectFilter] {
	return search.NewRelation(projectCond,
		search.Link{Child: schema.VirtualEntitiesEntityID, Parent: schema.UsersID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(user.Type()))},
		search.Link{Child: schema.EntityMembershipsMemberEntityID, Parent: schema.VirtualEntitiesID},
		search.Link{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsVirtualEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(entity.ProjectKind{}.Type()))},
		search.Link{Child: schema.ProjectsID, Parent: schema.VirtualEntitiesEntityID},
	)
}

// rolesRelation is the relation of a user to the roles granted to it.
func rolesRelation() search.Relation[user.RoleFilter] {
	return search.NewRelation(roleCond, search.Link{Child: schema.RoleUserRelationsUserID, Parent: schema.UsersID})
}

// domainCond is the condition of a filter on the columns of the domains.
func domainCond(f user.DomainFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.DomainsID, f.EntityID, false)...)
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DomainsName, *f.Name))
	}
	if f.Description != nil {
		cs = append(cs, search.Match(schema.DomainsDescription, *f.Description))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DomainsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.DomainsDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// projectCond is the condition of a filter on the columns of the projects.
func projectCond(f user.ProjectFilter) search.Cond {
	var cs []search.Cond
	for _, m := range []struct {
		col      schema.Col[string]
		f        *query.StringFilter
		nullable bool
	}{
		{schema.ProjectsName, f.Name, false}, {schema.ProjectsDescription, f.Description, true}, {schema.ProjectsIntegrationName, f.IntegrationName, true},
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
	cs = append(cs, uuidConds(schema.ProjectsID, f.EntityID, false)...)
	cs = append(cs, uuidConds(schema.ProjectsDomainID, f.DomainID, false)...)
	cs = append(cs, uuidConds(schema.ProjectsResourcePolicyID, f.ResourcePolicyID, true)...)
	cs = append(cs, uuidConds(schema.ProjectsStoragePolicyID, f.StoragePolicyID, true)...)
	cs = append(cs, uuidConds(schema.ProjectsStorageProfileID, f.StorageProfileID, true)...)
	cs = append(cs, uuidConds(schema.ProjectsSessionProfileID, f.SessionProfileID, true)...)
	cs = append(cs, uuidConds(schema.ProjectsCreatorID, f.CreatorID, true)...)
	if f.Type != nil {
		cs = append(cs, enumCond(schema.ProjectsType, f.Type, false))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ProjectsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ProjectsDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ProjectsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ProjectsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// roleCond is the condition of a filter on the columns of the role grants.
func roleCond(f user.RoleFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.RoleUserRelationsRoleID, f.RoleID, false)...)
	cs = append(cs, uuidConds(schema.RoleUserRelationsUserID, f.UserID, false)...)
	cs = append(cs, plainUUIDConds(schema.RoleUserRelationsGrantedBy, f.GrantedBy)...)
	if f.GrantedAt != nil {
		cs = append(cs, search.Time(schema.RoleUserRelationsGrantedAt, *f.GrantedAt))
	}
	return search.And(cs...)
}

// plainUUIDConds turns a UUID filter on a uuid column that has no typed id into conditions.
func plainUUIDConds(col schema.Col[uuid.UUID], f *query.UUIDFilter) []search.Cond {
	if f == nil {
		return nil
	}
	eqs := func(vs []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(col, v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(eqs(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(eqs(f.NotIn)...)))
	}
	return cs
}

// nullableTime is search.Time for a nullable column: a not-equals matches the NULL rows.
func nullableTime(col schema.Col[time.Time], f query.TimeFilter) search.Cond {
	if f.NotEquals == nil {
		return search.Time(col, f)
	}
	rest := f
	rest.NotEquals = nil
	notEquals := search.NotOrNull(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}))
	if rest == (query.TimeFilter{}) {
		return notEquals
	}
	return search.And(search.Time(col, rest), notEquals)
}

// nullableInt is search.Int for a nullable column: a notEquals and a notIn match the NULL rows.
func nullableInt(col schema.Col[int32], f query.IntFilter) search.Cond {
	rest := f
	rest.NotEquals, rest.NotIn = nil, nil
	var cs []search.Cond
	if !rest.IsEmpty() {
		cs = append(cs, search.Int(col, rest))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Int(col, query.IntFilter{Equals: f.NotEquals})))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Int(col, query.IntFilter{In: f.NotIn})))
	}
	if len(cs) == 0 {
		return search.Int(col, f)
	}
	return search.And(cs...)
}
