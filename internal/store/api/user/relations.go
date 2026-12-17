package userstore

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// relationLimits are the conditions that keep the related rows the acting user may read, one
// for each relation of a user. The zero Cond is no limit, as in the admin search.
type relationLimits struct {
	domain   search.Cond
	projects search.Cond
	roles    search.Cond
}

// mode is the condition of one mode of a relation filter and the condition every related row has to meet.
type mode struct{ match, rows search.Cond }

// stateRelation is a relation of a user with the rules of a related row that has a state:
// some, every and none keep the ready rows unless the filter of the mode names a state, and
// exists counts the ready rows only. limit is the condition on the related row that keeps the
// rows the acting user may read; it applies to every mode.
type stateRelation[F any] struct {
	links    []search.Link
	conds    func(F) []search.Cond
	hasState func(F) bool
	state    schema.Col[string]
	limit    search.Cond
}

// Cond turns the filter of a relation into a condition on the user. A mode with no
// condition, and a filter that sets no mode, are invalid.
func (r stateRelation[F]) Cond(f query.Relation[F]) search.Cond {
	// one returns the condition of a mode and the condition every related row has to meet.
	one := func(m F) (mode, bool) {
		cs := r.conds(m)
		if len(cs) == 0 {
			return mode{}, false
		}
		var ready search.Cond
		if r.state != "" && !r.hasState(m) {
			ready = search.Eq(r.state, string(lifecycle.StateReady))
		}
		return mode{match: search.And(cs...), rows: search.And(ready, r.limit)}, true
	}
	invalid := search.Invalid("some, every and none of a relation filter need at least one condition")
	var cs []search.Cond
	if f.Some != nil {
		m, ok := one(*f.Some)
		if !ok {
			return invalid
		}
		cs = append(cs, search.Reach(r.links, search.And(m.match, m.rows)))
	}
	if f.None != nil {
		m, ok := one(*f.None)
		if !ok {
			return invalid
		}
		cs = append(cs, search.Not(search.Reach(r.links, search.And(m.match, m.rows))))
	}
	if f.Every != nil {
		m, ok := one(*f.Every)
		if !ok {
			return invalid
		}
		cs = append(cs, search.Not(search.Reach(r.links, search.And(search.Not(m.match), m.rows))))
	}
	if f.Exists != nil {
		var ready search.Cond
		if r.state != "" {
			ready = search.Eq(r.state, string(lifecycle.StateReady))
		}
		has := search.Reach(r.links, search.And(ready, r.limit))
		if !*f.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// userProjectLinks are the links from a user to its projects: the node of the user, the
// memberships that hold it and the node of each project, then the project.
func userProjectLinks() []search.Link {
	return []search.Link{
		{Child: schema.VirtualEntitiesEntityID, Parent: schema.UsersID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(user.Type()))},
		{Child: schema.EntityMembershipsMemberEntityID, Parent: schema.VirtualEntitiesID},
		{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsVirtualEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(entity.ProjectKind{}.Type()))},
		{Child: schema.ProjectsID, Parent: schema.VirtualEntitiesEntityID},
	}
}

// domainRelation is the relation of a user to its domain, a to-one relation.
func domainRelation(lim relationLimits) stateRelation[user.DomainFilter] {
	return stateRelation[user.DomainFilter]{
		links: []search.Link{{Child: schema.DomainsID, Parent: schema.UsersDomainID}}, conds: domainConds,
		hasState: func(f user.DomainFilter) bool { return f.State != nil }, state: schema.DomainsState, limit: lim.domain,
	}
}

// projectsRelation is the relation of a user to its projects.
func projectsRelation(lim relationLimits) stateRelation[user.ProjectFilter] {
	return stateRelation[user.ProjectFilter]{
		links: userProjectLinks(), conds: projectConds,
		hasState: func(f user.ProjectFilter) bool { return f.State != nil }, state: schema.ProjectsState, limit: lim.projects,
	}
}

// rolesRelation is the relation of a user to the roles granted to it. The relation has no
// state.
func rolesRelation(lim relationLimits) stateRelation[user.RoleFilter] {
	return stateRelation[user.RoleFilter]{
		links: []search.Link{{Child: schema.RoleUserRelationsUserID, Parent: schema.UsersID}},
		conds: roleConds, limit: lim.roles,
	}
}

// domainConds are the conditions of a filter on the columns of the domains.
func domainConds(f user.DomainFilter) []search.Cond {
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
	return cs
}

// projectConds are the conditions of a filter on the columns of the projects.
func projectConds(f user.ProjectFilter) []search.Cond {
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
	return cs
}

// roleConds are the conditions of a filter on the columns of the role grants.
func roleConds(f user.RoleFilter) []search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.RoleUserRelationsRoleID, f.RoleID, false)...)
	cs = append(cs, uuidConds(schema.RoleUserRelationsUserID, f.UserID, false)...)
	cs = append(cs, plainUUIDConds(schema.RoleUserRelationsGrantedBy, f.GrantedBy)...)
	if f.GrantedAt != nil {
		cs = append(cs, search.Time(schema.RoleUserRelationsGrantedAt, *f.GrantedAt))
	}
	return cs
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
