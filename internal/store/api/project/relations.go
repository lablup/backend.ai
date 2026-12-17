package projectstore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// domainRelation is the relation of a project to its domain, a to-one relation.
func domainRelation() search.Relation[project.DomainFilter] {
	return search.NewRelation(domainCond, search.Link{Child: schema.DomainsID, Parent: schema.ProjectsDomainID})
}

// usersRelation is the relation of a project to its users: the node of the project, the
// memberships it holds and the node of each member, then the user.
func usersRelation() search.Relation[project.UserFilter] {
	return search.NewRelation(userCond,
		search.Link{Child: schema.VirtualEntitiesEntityID, Parent: schema.ProjectsID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(project.Type()))},
		search.Link{Child: schema.EntityMembershipsVirtualEntityID, Parent: schema.VirtualEntitiesID},
		search.Link{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsMemberEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(entity.UserKind{}.Type()))},
		search.Link{Child: schema.UsersID, Parent: schema.VirtualEntitiesEntityID},
	)
}

// registriesRelation is the relation of a project to its container registry namespaces.
func registriesRelation() search.Relation[project.RegistryFilter] {
	return search.NewRelation(registryCond, search.Link{Child: schema.ProjectContainerRegistryRelationsProjectID, Parent: schema.ProjectsID})
}

// domainCond is the condition of a filter on the columns of the domains.
func domainCond(f project.DomainFilter) search.Cond {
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

// userCond is the condition of a filter on the columns of the users.
func userCond(f project.UserFilter) search.Cond {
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
		cs = append(cs, nullableTime(schema.UsersTotpActivatedAt, *f.TOTPActivatedAt))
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
	return search.And(cs...)
}

// registryCond is the condition of a filter on the columns of the relations to the namespaces.
func registryCond(f project.RegistryFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.ProjectContainerRegistryRelationsProjectID, f.ProjectID, false)...)
	cs = append(cs, uuidConds(schema.ProjectContainerRegistryRelationsNamespaceID, f.NamespaceID, false)...)
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.ProjectContainerRegistryRelationsIsDefault, *f.IsDefault))
	}
	return search.And(cs...)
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
