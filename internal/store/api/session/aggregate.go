package sessionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalAggregate counts the sessions of the whole table, in total and for each group (the gate
// of GlobalSearch). The filter is that of GlobalSearch, so the count of the total is the total of
// a search with the same filter. One statement reads the total and the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in session.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// ScopedAggregates answers the aggregate for each scope, in request order (the gate of
// ScopedSearch for the scope). A scope the acting user may not read, or that does not exist, has
// the reason in Err, and the others are still answered. The sessions of a domain are those of its
// projects.
func (s *Store) ScopedAggregates(ctx context.Context, in session.ScopedAggregateInput) ([]session.ScopedAggregate, error) {
	if len(in.Scopes) == 0 || len(in.Scopes) > session.MaxAggregateScopes {
		return nil, errcode.NewEntity(session.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("a scoped aggregate names 1 to 100 scopes")
	}
	out := make([]session.ScopedAggregate, len(in.Scopes))
	for i, sc := range in.Scopes {
		out[i].Scope = sc
		res, err := pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in.AggregateInput, scope: &sc})
		if err != nil {
			out[i].Err = err
			continue
		}
		out[i].Result = res
	}
	return out, nil
}

// aggregateRead is the read of GlobalAggregate and, with a scope, of one entry of ScopedAggregates.
type aggregateRead struct {
	s     *Store
	in    session.AggregateInput
	scope *session.Scope
}

func (r aggregateRead) Requirement() rbac.Requirement {
	if r.scope == nil {
		return rbac.GlobalRequirement{Op: session.SearchOperation()}
	}
	return rbac.ScopeRequirement{Op: session.ScopedSearchOperation(), Scopes: []entity.RuntimeID{r.scope.Runtime()}}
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
	where := r.s.filterCond(r.in.Filter)
	if r.scope != nil {
		in, err := r.s.scopeCond(ctx, tx, *r.scope)
		if err != nil {
			return query.AggregateResult{}, err
		}
		where = search.And(where, in)
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: where, Groups: groups, Order: order, Limit: r.in.Limit})
}

// scopeCond is the condition that holds for the sessions of one scope.
func (s *Store) scopeCond(ctx context.Context, tx pgx.Tx, sc session.Scope) (search.Cond, error) {
	switch sc.Kind {
	case session.ScopeProject:
		return search.Eq(schema.SessionsProjectID, entity.NewID[entity.ProjectKind](sc.ID.UUID)), nil
	case session.ScopeUser:
		return search.Eq(schema.SessionsUserID, entity.NewID[entity.UserKind](sc.ID.UUID)), nil
	case session.ScopeDomain:
		projects, err := s.q.ProjectsOfDomains(ctx, tx, []uuid.UUID{sc.ID.UUID})
		if err != nil {
			return search.Cond{}, db.TranslateError(err, session.Type(), errcode.Search)
		}
		return search.In(schema.SessionsProjectID, projects), nil
	}
	return search.Cond{}, invalidSearch("unknown scope kind")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(session.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// aggregateGroups maps the group fields of a request to the columns. None takes an interval
// or a time zone.
func aggregateGroups(in []query.Group[session.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group takes no interval or time zone")
		}
		switch g.Field {
		case session.GroupState:
			out[i] = search.TextGroup(schema.SessionsState)
		case session.GroupKind:
			out[i] = search.TextGroup(schema.SessionsSessionType)
		case session.GroupResourceGroup:
			out[i] = search.IDGroup(schema.SessionsResourceGroupID)
		case session.GroupProject:
			out[i] = search.IDGroup(schema.SessionsProjectID)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// groupKeyIndex returns the index of f in the group list. An order by a key not in the list is
// invalid.
func groupKeyIndex(groups []query.Group[session.GroupField], f session.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

// partField is the group field a key part of an aggregate order names.
func partField(p session.AggregatePart) (session.GroupField, bool) {
	switch p {
	case session.PartState:
		return session.GroupState, true
	case session.PartKind:
		return session.GroupKind, true
	case session.PartResourceGroup:
		return session.GroupResourceGroup, true
	case session.PartProject:
		return session.GroupProject, true
	case session.PartCount:
		return 0, false
	}
	return 0, false
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in session.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == session.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field, ok := partField(o.Field)
		if !ok {
			return nil, invalidSearch("unknown order part")
		}
		idx, err := groupKeyIndex(in.GroupBy, field)
		if err != nil {
			return nil, err
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}
