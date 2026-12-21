package projectstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the projects of the domains, users, resource groups and container
// registry namespaces in scopes. The caller needs the READ of the projects in every scope. A
// project is in a domain when its domain_id is the domain, in a user when the node of the
// project holds the node of the user, in a resource group when the project has a relation to
// it, and in a namespace when the project has a relation to it. A project in any of the scopes
// is returned. A filter with no state condition returns the ready projects only. A read records
// no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []project.Scope, in project.SearchInput) (query.Result[project.Project], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the projects of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope project.Scope, in project.SearchInput) (query.Result[project.Project], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: project.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []project.Scope{scope}, in: in})
}

// MySearch searches the projects the acting user is in.
func (s *Store) MySearch(ctx context.Context, in project.SearchInput) (query.Result[project.Project], error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[project.Project]{}, errcode.NewEntity(project.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, []project.Scope{project.UserScope(acting.ID)}, in)
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []project.Scope
	in     project.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: project.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[project.Project], error) {
	in, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[project.Project]{}, err
	}
	scope, err := r.s.scopeCond(ctx, tx, r.scopes)
	if err != nil {
		return query.Result[project.Project]{}, err
	}
	lim, err := r.s.limitsOf(ctx, tx, r.in.Filter, scope)
	if err != nil {
		return query.Result[project.Project]{}, err
	}
	in.Where = search.And(scope, r.s.withDefaultStateLimited(r.in.Filter, lim))
	return r.s.searcher.Global(ctx, tx, in)
}

// scopeCond is the condition that a project is in one of the scopes.
func (s *Store) scopeCond(ctx context.Context, tx pgx.Tx, scopes []project.Scope) (search.Cond, error) {
	var domains []entity.DomainID
	var groups []entity.ResourceGroupID
	var namespaces []entity.ContainerRegistryNamespaceID
	var users []uuid.UUID
	for _, sc := range scopes {
		switch sc.Kind {
		case project.ScopeDomain:
			domains = append(domains, entity.NewID[entity.DomainKind](sc.ID.UUID))
		case project.ScopeResourceGroup:
			groups = append(groups, entity.NewID[entity.ResourceGroupKind](sc.ID.UUID))
		case project.ScopeNamespace:
			namespaces = append(namespaces, entity.NewID[entity.ContainerRegistryNamespaceKind](sc.ID.UUID))
		case project.ScopeUser:
			users = append(users, sc.ID.UUID)
		}
	}
	var anyOf []search.Cond
	if len(domains) > 0 {
		anyOf = append(anyOf, search.In(schema.ProjectsDomainID, domains))
	}
	if len(groups) > 0 {
		anyOf = append(anyOf, search.Exists(schema.ProjectResourceGroupRelationsProjectID,
			search.In(schema.ProjectResourceGroupRelationsResourceGroupID, groups)))
	}
	if len(namespaces) > 0 {
		anyOf = append(anyOf, search.Exists(schema.ProjectContainerRegistryRelationsProjectID,
			search.In(schema.ProjectContainerRegistryRelationsNamespaceID, namespaces)))
	}
	if len(users) > 0 {
		ids, err := s.q.ListProjectsOfUsers(ctx, tx, users)
		if err != nil {
			return search.Cond{}, db.TranslateError(err, project.Type(), errcode.Search)
		}
		projects := make([]entity.ProjectID, len(ids))
		for i, id := range ids {
			projects[i] = entity.NewID[entity.ProjectKind](id)
		}
		anyOf = append(anyOf, search.In(schema.ProjectsID, projects))
	}
	if len(anyOf) == 0 {
		return search.Cond{}, invalidSearch("a scope is required")
	}
	return search.Or(anyOf...), nil
}

// GlobalCursorSearch reads the projects after a cursor, newest first (superadmin). A filter with
// no state condition returns the ready projects only.
func (s *Store) GlobalCursorSearch(ctx context.Context, in project.CursorInput) (project.CursorPage, error) {
	return pipeline.Read(ctx, s.std.Pipeline, cursorRead{s: s, in: in})
}

// cursorRead is the read of GlobalCursorSearch.
type cursorRead struct {
	s  *Store
	in project.CursorInput
}

func (cursorRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: project.CursorSearchOperation()}
}

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (project.CursorPage, error) {
	q := search.CursorQuery{Where: r.s.withDefaultState(r.in.Filter), Limit: r.in.First, Columns: searchColumns()}
	if r.in.After != nil {
		c, err := r.s.spec.ParseCursor(*r.in.After)
		if err != nil {
			return project.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := r.s.searcher.GlobalCursor(ctx, tx, q)
	if err != nil {
		return project.CursorPage{}, err
	}
	page := project.CursorPage{Items: make([]project.CursorItem, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].Project = res.Items[i]
		}
	}
	return page, nil
}

// GlobalAggregate computes the values of the projects of the whole table, in total and for each
// group (superadmin). The filter is that of GlobalSearch, so the count of the total is the
// total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in project.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in project.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: project.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where: r.s.withDefaultState(r.in.Filter), Groups: groups, Order: order, Limit: r.in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(project.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[project.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		switch g.Field {
		case project.GroupDomain:
			out[i] = search.IDGroup(schema.ProjectsDomainID)
		case project.GroupType:
			out[i] = search.TextGroup(schema.ProjectsType)
		case project.GroupState:
			out[i] = search.TextGroup(schema.ProjectsState)
		case project.GroupCreatedAt:
			if g.Interval == nil || g.Timezone == nil {
				return nil, invalidSearch("a time group needs an interval and a time zone")
			}
			out[i] = search.TimeGroup(schema.ProjectsCreatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalidSearch("unknown group field")
		}
		if !g.Field.IsTime() && (g.Interval != nil || g.Timezone != nil) {
			return nil, invalidSearch("only a time group takes an interval or a time zone")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in project.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == project.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field := partGroup(o.Field)
		idx := -1
		for j, g := range in.GroupBy {
			if g.Field == field {
				idx = j
			}
		}
		if idx < 0 {
			return nil, invalidSearch("an order by a group key needs the field in groupBy")
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}

// partGroup is the group field an order by a group key refers to.
func partGroup(p project.AggregatePart) project.GroupField {
	switch p {
	case project.PartType:
		return project.GroupType
	case project.PartState:
		return project.GroupState
	case project.PartCreatedAt:
		return project.GroupCreatedAt
	case project.PartDomain, project.PartCount:
		return project.GroupDomain
	}
	return project.GroupDomain
}
