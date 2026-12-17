package resourcepolicystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/resourcepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// relatedLimit is the users, projects and domains a scoped search may relate: the ones the acting
// user may read. A nil field relates every row, as does a nil *relatedLimit.
type relatedLimit struct {
	users    *[]entity.UserID
	projects *[]entity.ProjectID
	domains  *[]entity.DomainID
}

func (l *relatedLimit) usersOf() *[]entity.UserID {
	if l == nil {
		return nil
	}
	return l.users
}

func (l *relatedLimit) projectsOf() *[]entity.ProjectID {
	if l == nil {
		return nil
	}
	return l.projects
}

func (l *relatedLimit) domainsOf() *[]entity.DomainID {
	if l == nil {
		return nil
	}
	return l.domains
}

// relationUse tells which relations a filter, with the filters nested in it, uses.
type relationUse struct{ users, projects, domains bool }

func usedRelations(f resourcepolicy.Filter) relationUse {
	u := relationUse{users: f.Users != nil, projects: f.Projects != nil, domains: f.Domains != nil}
	for _, list := range [][]resourcepolicy.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			c := usedRelations(n)
			u.users, u.projects, u.domains = u.users || c.users, u.projects || c.projects, u.domains || c.domains
		}
	}
	return u
}

// relatedLimitOf decides the rows a scoped search relates. The users, projects and domains are
// not owned by the policy: each is read with its own READ, so a filter on a relation sees the
// rows of the policies of the scopes that the acting user may read and none of the others. A
// relation the filter does not use reads nothing, and a user that passes every decision of a
// relation is not limited on it.
func (s *Store) relatedLimitOf(ctx context.Context, tx pgx.Tx, f resourcepolicy.Filter, scopes []entity.RuntimeID) (*relatedLimit, error) {
	use := usedRelations(f)
	if !use.users && !use.projects && !use.domains {
		return nil, nil
	}
	var in struct{ users, projects, domains []uuid.UUID }
	for _, sc := range scopes {
		switch sc.Type {
		case entity.UserKind{}.Type():
			in.users = append(in.users, sc.UUID)
		case entity.ProjectKind{}.Type():
			in.projects = append(in.projects, sc.UUID)
		case entity.DomainKind{}.Type():
			in.domains = append(in.domains, sc.UUID)
		}
	}
	rd := gateRead{tx: tx, gate: s.std.Pipeline.Gate}
	lim := &relatedLimit{}
	var err error
	if use.users {
		lim.users, err = readableRelated(ctx, rd, resourcepolicy.FilterByUsersOperation(), func() ([]entity.UserID, error) {
			return pages(func(limit, offset int32) ([]entity.UserID, error) {
				return s.q.ListUsersOfScopePolicies(ctx, tx, sqlgen.ListUsersOfScopePoliciesParams{UserIds: in.users, ProjectIds: in.projects, DomainIds: in.domains, PageLimit: limit, PageOffset: offset})
			})
		})
		if err != nil {
			return nil, err
		}
	}
	if use.projects {
		lim.projects, err = readableRelated(ctx, rd, resourcepolicy.FilterByProjectsOperation(), func() ([]entity.ProjectID, error) {
			return pages(func(limit, offset int32) ([]entity.ProjectID, error) {
				return s.q.ListProjectsOfScopePolicies(ctx, tx, sqlgen.ListProjectsOfScopePoliciesParams{UserIds: in.users, ProjectIds: in.projects, DomainIds: in.domains, PageLimit: limit, PageOffset: offset})
			})
		})
		if err != nil {
			return nil, err
		}
	}
	if use.domains {
		lim.domains, err = readableRelated(ctx, rd, resourcepolicy.FilterByDomainsOperation(), func() ([]entity.DomainID, error) {
			return pages(func(limit, offset int32) ([]entity.DomainID, error) {
				return s.q.ListDomainsOfScopePolicies(ctx, tx, sqlgen.ListDomainsOfScopePoliciesParams{UserIds: in.users, ProjectIds: in.projects, DomainIds: in.domains, PageLimit: limit, PageOffset: offset})
			})
		})
		if err != nil {
			return nil, err
		}
	}
	return lim, nil
}

// gateRead is the transaction and the gate of a decision on the related rows.
type gateRead struct {
	tx   pgx.Tx
	gate *rbacstore.Gate
}

// candidatePage is the number of ids one statement reads when the candidate rows are listed; a
// page shorter than it is the last one, so no statement counts the rows.
const candidatePage = 1000

// pages reads a list page by page.
func pages[T any](read func(limit, offset int32) ([]T, error)) ([]T, error) {
	var out []T
	for offset := int32(0); ; offset += candidatePage {
		got, err := read(candidatePage, offset)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
		if len(got) < candidatePage {
			return out, nil
		}
	}
}

// readableRelated returns the ids among those found that the acting user may read (op), or nil
// when the user passes every decision of op, without reading the candidates.
func readableRelated[K entity.Kind](ctx context.Context, rd gateRead, op rbac.BulkOp, found func() ([]entity.ID[K], error)) (*[]entity.ID[K], error) {
	gate, tx := rd.gate, rd.tx
	all, err := gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return nil, err
	}
	candidates, err := found()
	if err != nil {
		return nil, db.TranslateError(err, resourcepolicy.Type(), errcode.Search)
	}
	ids := make([]entity.RuntimeID, len(candidates))
	for i, c := range candidates {
		ids[i] = c.Runtime()
	}
	decision, err := gate.Bulk(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	out := make([]entity.ID[K], 0, len(decision.Allowed))
	for _, id := range decision.Allowed {
		v, err := entity.As[K](id)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return &out, nil
}

// readyUnlessState is the default condition of a related row: state ready unless its filter
// names a state.
func readyUnlessState(named bool, col schema.Col[string]) search.Cond {
	if named {
		return search.Cond{}
	}
	return search.Eq(col, string(lifecycle.StateReady))
}

// policyLink is the link from the policy to the rows of a table whose foreign key column join is
// the id of the policy and that are readable (the ids of limit, none for no limit).
func policyLink[K entity.Kind](join schema.Col[entity.ResourcePolicyID], id schema.Col[entity.ID[K]], limit *[]entity.ID[K]) search.Link {
	l := search.Link{Child: join, Parent: schema.ResourcePoliciesID}
	if limit != nil {
		l.Where = search.In(id, *limit)
	}
	return l
}

// usersRelation is the condition of the users filter of the policy.
func usersRelation(limit *[]entity.UserID, r query.Relation[resourcepolicy.UserFilter]) search.Cond {
	ready := func(f resourcepolicy.UserFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.UsersState)
	}
	return search.NewRelation(userCond, policyLink(schema.UsersResourcePolicyID, schema.UsersID, limit)).WithDefault(ready).Cond(r)
}

// projectsRelation is the condition of the projects filter of the policy.
func projectsRelation(limit *[]entity.ProjectID, r query.Relation[resourcepolicy.ProjectFilter]) search.Cond {
	ready := func(f resourcepolicy.ProjectFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.ProjectsState)
	}
	return search.NewRelation(projectCond, policyLink(schema.ProjectsResourcePolicyID, schema.ProjectsID, limit)).WithDefault(ready).Cond(r)
}

// domainsRelation is the condition of the domains filter of the policy.
func domainsRelation(limit *[]entity.DomainID, r query.Relation[resourcepolicy.DomainFilter]) search.Cond {
	ready := func(f resourcepolicy.DomainFilter) search.Cond {
		return readyUnlessState(f.State != nil, schema.DomainsState)
	}
	return search.NewRelation(domainCond, policyLink(schema.DomainsResourcePolicyID, schema.DomainsID, limit)).WithDefault(ready).Cond(r)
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
