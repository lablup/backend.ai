package projectstore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// relationLimits are the conditions that keep the related rows the acting user may read, one
// for each relation of a project. The zero Cond is no limit, as in the admin search.
type relationLimits struct {
	domain     search.Cond
	users      search.Cond
	registries search.Cond
}

// mode is the condition of one mode of a relation filter and the condition every related row has to meet.
type mode struct{ match, rows search.Cond }

// stateRelation is a relation of a project with the rules of a related row that has a state:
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

// Cond turns the filter of a relation into a condition on the project. A mode with no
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

// projectUserLinks are the links from a project to its users: the node of the project, the
// memberships it holds and the node of each member, then the user.
func projectUserLinks() []search.Link {
	return []search.Link{
		{Child: schema.VirtualEntitiesEntityID, Parent: schema.ProjectsID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(project.Type()))},
		{Child: schema.EntityMembershipsVirtualEntityID, Parent: schema.VirtualEntitiesID},
		{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsMemberEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(entity.UserKind{}.Type()))},
		{Child: schema.UsersID, Parent: schema.VirtualEntitiesEntityID},
	}
}

// domainRelation is the relation of a project to its domain, a to-one relation.
func domainRelation(lim relationLimits) stateRelation[project.DomainFilter] {
	return stateRelation[project.DomainFilter]{
		links: []search.Link{{Child: schema.DomainsID, Parent: schema.ProjectsDomainID}}, conds: domainConds,
		hasState: func(f project.DomainFilter) bool { return f.State != nil }, state: schema.DomainsState, limit: lim.domain,
	}
}

// usersRelation is the relation of a project to its users.
func usersRelation(lim relationLimits) stateRelation[project.UserFilter] {
	return stateRelation[project.UserFilter]{
		links: projectUserLinks(), conds: userConds,
		hasState: func(f project.UserFilter) bool { return f.State != nil }, state: schema.UsersState, limit: lim.users,
	}
}

// registriesRelation is the relation of a project to its container registry namespaces. The
// relation has no state.
func registriesRelation(lim relationLimits) stateRelation[project.RegistryFilter] {
	return stateRelation[project.RegistryFilter]{
		links: []search.Link{{Child: schema.ProjectContainerRegistryRelationsProjectID, Parent: schema.ProjectsID}},
		conds: registryConds, limit: lim.registries,
	}
}

// domainConds are the conditions of a filter on the columns of the domains.
func domainConds(f project.DomainFilter) []search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.DomainsID, f.EntityID, false)...)
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DomainsName, *f.Name))
	}
	if f.Description != nil {
		cs = append(cs, search.MatchNullable(schema.DomainsDescription, *f.Description))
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

// userConds are the conditions of a filter on the columns of the users.
func userConds(f project.UserFilter) []search.Cond {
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
	if f.State != nil {
		cs = append(cs, enumCond(schema.UsersState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.UsersDesiredState, f.DesiredState, true))
	}
	for _, b := range []struct {
		col schema.Col[bool]
		v   *bool
	}{
		{schema.UsersIsActive, f.IsActive}, {schema.UsersEmailVerified, f.EmailVerified},
		{schema.UsersNeedPasswordChange, f.NeedPasswordChange}, {schema.UsersTotpActivated, f.TOTPActivated},
	} {
		if b.v != nil {
			cs = append(cs, search.Eq(b.col, *b.v))
		}
	}
	if f.TOTPActivatedAt != nil {
		cs = append(cs, search.TimeNullable(schema.UsersTotpActivatedAt, *f.TOTPActivatedAt))
	}
	if f.ContainerUID != nil {
		cs = append(cs, nullableInt(schema.UsersContainerUid, *f.ContainerUID))
	}
	if f.ContainerMainGid != nil {
		cs = append(cs, nullableInt(schema.UsersContainerMainGid, *f.ContainerMainGid))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.UsersCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.UsersUpdatedAt, *f.UpdatedAt))
	}
	return cs
}

// registryConds are the conditions of a filter on the columns of the relations to the namespaces.
func registryConds(f project.RegistryFilter) []search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.ProjectContainerRegistryRelationsProjectID, f.ProjectID, false)...)
	cs = append(cs, uuidConds(schema.ProjectContainerRegistryRelationsNamespaceID, f.NamespaceID, false)...)
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.ProjectContainerRegistryRelationsIsDefault, *f.IsDefault))
	}
	return cs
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
