package userstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the users of the domains, projects and roles in scopes. The caller
// needs the READ of the users in every scope. A user is in a domain when its domain_id is the
// domain, in a project when the node of the project holds the node of the user, and in a role
// when the role is granted to it. A user in any of the scopes is returned. A filter with no
// state condition returns the ready users only. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []user.Scope, in user.SearchInput) (query.Result[user.User], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the users of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope user.Scope, in user.SearchInput) (query.Result[user.User], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: user.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []user.Scope{scope}, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []user.Scope
	in     user.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: user.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[user.User], error) {
	in, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[user.User]{}, err
	}
	scope, err := r.s.scopeCond(ctx, tx, r.scopes)
	if err != nil {
		return query.Result[user.User]{}, err
	}
	lim, err := r.s.limitsOf(ctx, tx, r.in.Filter, scope)
	if err != nil {
		return query.Result[user.User]{}, err
	}
	in.Where = search.And(scope, r.s.withDefaultStateLimited(r.in.Filter, lim))
	return r.s.searcher.Global(ctx, tx, in)
}

// scopeCond is the condition that a user is in one of the scopes.
func (s *Store) scopeCond(ctx context.Context, tx pgx.Tx, scopes []user.Scope) (search.Cond, error) {
	var domains []entity.DomainID
	var roles []entity.RoleID
	var projects []uuid.UUID
	for _, sc := range scopes {
		switch sc.Kind {
		case user.ScopeDomain:
			domains = append(domains, entity.NewID[entity.DomainKind](sc.ID.UUID))
		case user.ScopeRole:
			roles = append(roles, entity.NewID[entity.RoleKind](sc.ID.UUID))
		case user.ScopeProject:
			projects = append(projects, sc.ID.UUID)
		}
	}
	var any []search.Cond
	if len(domains) > 0 {
		any = append(any, search.In(schema.UsersDomainID, domains))
	}
	if len(roles) > 0 {
		any = append(any, search.Exists(schema.RoleUserRelationsUserID, search.In(schema.RoleUserRelationsRoleID, roles)))
	}
	if len(projects) > 0 {
		ids, err := s.q.ListUsersOfProjects(ctx, tx, projects)
		if err != nil {
			return search.Cond{}, db.TranslateError(err, user.Type(), errcode.Search)
		}
		users := make([]entity.UserID, len(ids))
		for i, id := range ids {
			users[i] = entity.NewID[entity.UserKind](id)
		}
		any = append(any, search.In(schema.UsersID, users))
	}
	if len(any) == 0 {
		return search.Cond{}, errcode.NewEntity(user.Type(), errcode.Search, errcode.InvalidInput).WithMsg("a scope is required")
	}
	return search.Or(any...), nil
}

// GlobalCursorSearch reads the users after a cursor, newest first (superadmin). A filter with no
// state condition returns the ready users only.
func (s *Store) GlobalCursorSearch(ctx context.Context, in user.CursorInput) (user.CursorPage, error) {
	return pipeline.Read(ctx, s.std.Pipeline, cursorRead{s: s, in: in})
}

// cursorRead is the read of GlobalCursorSearch.
type cursorRead struct {
	s  *Store
	in user.CursorInput
}

func (cursorRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: user.CursorSearchOperation()}
}

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (user.CursorPage, error) {
	q := search.CursorQuery{Where: r.s.withDefaultState(r.in.Filter), Limit: r.in.First, Columns: searchColumns()}
	if r.in.After != nil {
		c, err := r.s.spec.ParseCursor(*r.in.After)
		if err != nil {
			return user.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := r.s.searcher.GlobalCursor(ctx, tx, q)
	if err != nil {
		return user.CursorPage{}, err
	}
	page := user.CursorPage{Items: make([]user.CursorItem, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].User = res.Items[i]
		}
	}
	return page, nil
}

// GlobalAggregate computes the values of the users of the whole table, in total and for each
// group (superadmin). The filter is that of GlobalSearch, so the count of the total is the
// total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in user.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in user.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: user.AggregateOperation()}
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
	return errcode.NewEntity(user.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[user.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		switch g.Field {
		case user.GroupDomain:
			out[i] = search.IDGroup(schema.UsersDomainID)
		case user.GroupRole:
			out[i] = search.TextGroup(schema.UsersRole)
		case user.GroupState:
			out[i] = search.TextGroup(schema.UsersState)
		case user.GroupIsActive:
			out[i] = search.BoolGroup(schema.UsersIsActive)
		case user.GroupCreatedAt:
			if g.Interval == nil || g.Timezone == nil {
				return nil, invalidSearch("a time group needs an interval and a time zone")
			}
			out[i] = search.TimeGroup(schema.UsersCreatedAt, *g.Interval, *g.Timezone)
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
func aggregateOrder(in user.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == user.PartCount {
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
func partGroup(p user.AggregatePart) user.GroupField {
	switch p {
	case user.PartRole:
		return user.GroupRole
	case user.PartState:
		return user.GroupState
	case user.PartIsActive:
		return user.GroupIsActive
	case user.PartCreatedAt:
		return user.GroupCreatedAt
	case user.PartDomain, user.PartCount:
		return user.GroupDomain
	}
	return user.GroupDomain
}
