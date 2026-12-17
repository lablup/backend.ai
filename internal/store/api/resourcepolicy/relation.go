package resourcepolicystore

import (
	"reflect"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// policyLink is the link from the policy to the rows of a table whose foreign key column join
// is the id of the policy and that match where.
func policyLink(join schema.Col[entity.ResourcePolicyID], where search.Cond) search.Link {
	return search.Link{Child: join, Parent: schema.ResourcePoliciesID, Where: where}
}

// relationSpec is how one relation of the policy reads its related rows: the link, the condition
// of a filter, the ready limit of a filter and the state column.
type relationSpec[F any] struct {
	link     search.Link
	child    func(F) search.Cond
	ready    func(F) search.Cond
	stateCol schema.Col[string]
}

// relationCond turns a relation filter into a condition, as search.Relation does, except that
// each mode limits the related rows to the ready ones unless its own filter names a state
// (ready), and exists counts the ready rows: a mode that names a state does not lift the limit of
// another mode. every is the negation of a Reach to a ready row that does not match.
func relationCond[F any](rel relationSpec[F], r query.Relation[F]) search.Cond {
	links, child, ready, stateCol := []search.Link{rel.link}, rel.child, rel.ready, rel.stateCol
	mode := func(f F, negate bool) search.Cond {
		if reflect.ValueOf(f).IsZero() {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		c := child(f)
		if negate {
			c = search.Not(c)
		}
		return search.Reach(links, search.And(c, ready(f)))
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, mode(*r.Some, false))
	}
	if r.None != nil {
		cs = append(cs, search.Not(mode(*r.None, false)))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(mode(*r.Every, true)))
	}
	if r.Exists != nil {
		has := search.Reach(links, search.Eq(stateCol, string(lifecycle.StateReady)))
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// readyUnlessState limits a filter that names no state to the rows with state ready.
func readyUnlessState(named bool, col schema.Col[string]) search.Cond {
	if named {
		return search.Cond{}
	}
	return search.Eq(col, string(lifecycle.StateReady))
}

// scopeLimit limits the related rows of a scoped search to the users, projects and domains of
// the scopes the caller may read, so a filter does not see a row of another scope. A nil
// *scopeLimit (the global search) limits nothing.
type scopeLimit struct {
	users    []entity.UserID
	projects []entity.ProjectID
	domains  []entity.DomainID
}

// limitOf collects the ids of the granted scopes by type.
func limitOf(scopes []entity.RuntimeID) *scopeLimit {
	l := &scopeLimit{}
	for _, sc := range scopes {
		switch sc.Type {
		case entity.UserKind{}.Type():
			l.users = append(l.users, entity.NewID[entity.UserKind](sc.UUID))
		case entity.ProjectKind{}.Type():
			l.projects = append(l.projects, entity.NewID[entity.ProjectKind](sc.UUID))
		case entity.DomainKind{}.Type():
			l.domains = append(l.domains, entity.NewID[entity.DomainKind](sc.UUID))
		}
	}
	return l
}

// usersRelation is the relation to the users of the policy, limited to the scopes of l.
func usersRelation(l *scopeLimit, r query.Relation[resourcepolicy.UserFilter]) search.Cond {
	var where search.Cond
	if l != nil {
		where = search.In(schema.UsersID, l.users)
	}
	ready := func(f resourcepolicy.UserFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.UsersState)
	}
	return relationCond(relationSpec[resourcepolicy.UserFilter]{link: policyLink(schema.UsersResourcePolicyID, where), child: userCond, ready: ready, stateCol: schema.UsersState}, r)
}

// projectsRelation is the relation to the projects of the policy, limited to the scopes of l.
func projectsRelation(l *scopeLimit, r query.Relation[resourcepolicy.ProjectFilter]) search.Cond {
	var where search.Cond
	if l != nil {
		where = search.In(schema.ProjectsID, l.projects)
	}
	ready := func(f resourcepolicy.ProjectFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.ProjectsState)
	}
	return relationCond(relationSpec[resourcepolicy.ProjectFilter]{link: policyLink(schema.ProjectsResourcePolicyID, where), child: projectCond, ready: ready, stateCol: schema.ProjectsState}, r)
}

// domainsRelation is the relation to the domains of the policy, limited to the scopes of l.
func domainsRelation(l *scopeLimit, r query.Relation[resourcepolicy.DomainFilter]) search.Cond {
	var where search.Cond
	if l != nil {
		where = search.In(schema.DomainsID, l.domains)
	}
	ready := func(f resourcepolicy.DomainFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.DomainsState)
	}
	return relationCond(relationSpec[resourcepolicy.DomainFilter]{link: policyLink(schema.DomainsResourcePolicyID, where), child: domainCond, ready: ready, stateCol: schema.DomainsState}, r)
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
	if f.ContainerUID != nil {
		cs = append(cs, intCond(schema.UsersContainerUid, *f.ContainerUID))
	}
	if f.ContainerMainGid != nil {
		cs = append(cs, intCond(schema.UsersContainerMainGid, *f.ContainerMainGid))
	}
	if f.TotpActivated != nil {
		cs = append(cs, search.Eq(schema.UsersTotpActivated, *f.TotpActivated))
	}
	if f.TotpActivatedAt != nil {
		cs = append(cs, nullableTime(schema.UsersTotpActivatedAt, *f.TotpActivatedAt))
	}
	if f.NeedPasswordChange != nil {
		cs = append(cs, search.Eq(schema.UsersNeedPasswordChange, *f.NeedPasswordChange))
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
