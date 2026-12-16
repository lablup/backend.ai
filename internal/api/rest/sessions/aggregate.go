package sessionsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// AdminAggregateSessions counts the sessions in total and for each group.
func (h *Handler) AdminAggregateSessions(ctx context.Context, req gen.AdminAggregateSessionsRequestObject) (gen.AdminAggregateSessionsResponseObject, error) {
	in := session.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := filter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
		var err error
		if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateSessions200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// ScopedAggregateSessions counts the sessions of each scope; a scope the caller may not read is
// answered with its error.
func (h *Handler) ScopedAggregateSessions(ctx context.Context, req gen.ScopedAggregateSessionsRequestObject) (gen.ScopedAggregateSessionsResponseObject, error) {
	b := req.Body
	in := session.ScopedAggregateInput{Scopes: make([]session.Scope, len(b.Scope))}
	var err error
	for i, sc := range b.Scope {
		if in.Scopes[i], err = aggregateScope(sc); err != nil {
			return nil, err
		}
	}
	in.Limit = b.Limit
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
		return nil, err
	}
	if b.OrderBy != nil {
		if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedAggregates(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ScopedSessionAggregateList{Items: make([]gen.ScopedSessionAggregate, len(res))}
	for i, a := range res {
		item := gen.ScopedSessionAggregate{
			Scope:  gen.SessionScopeRef{Type: string(a.Scope.ID.Type), Id: a.Scope.ID.UUID},
			Groups: []gen.SessionAggregateGroup{},
		}
		if a.Err != nil {
			msg := failureMessage(a.Err)
			item.Error = &msg
		} else {
			v := aggregateResult(in.GroupBy, a.Result)
			item.Total, item.Groups = &v.Total, v.Groups
		}
		out.Items[i] = item
	}
	return gen.ScopedAggregateSessions200JSONResponse(out), nil
}

// aggregateScope converts a scope of a scoped aggregate: exactly one of the three ids is set.
func aggregateScope(s gen.SessionAggregateScope) (session.Scope, error) {
	switch {
	case s.DomainId != nil && s.ProjectId == nil && s.UserId == nil:
		return session.DomainScope(entity.NewID[entity.DomainKind](*s.DomainId)), nil
	case s.ProjectId != nil && s.DomainId == nil && s.UserId == nil:
		return session.ProjectScope(entity.NewID[entity.ProjectKind](*s.ProjectId)), nil
	case s.UserId != nil && s.DomainId == nil && s.ProjectId == nil:
		return session.UserScope(entity.NewID[entity.UserKind](*s.UserId)), nil
	}
	return session.Scope{}, sessionapi.InvalidInput(errcode.Search, "a scope sets exactly one of domain_id, project_id and user_id")
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.SessionGroupBy) ([]query.Group[session.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[session.GroupField]
	for _, e := range []struct {
		field session.GroupField
		group *gen.EnumGroup
	}{{session.GroupState, g.State}, {session.GroupKind, g.SessionType}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, sessionapi.InvalidFilter(sessionapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[session.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field session.GroupField
		group *gen.UUIDGroup
	}{{session.GroupResourceGroup, g.ResourceGroupId}, {session.GroupProject, g.ProjectId}} {
		if e.group != nil {
			out = append(out, query.Group[session.GroupField]{Field: e.field})
		}
	}
	return out, nil
}

func aggregateOrders(keys []gen.SessionAggregateOrderBy) ([]query.Order[session.AggregatePart], error) {
	out := make([]query.Order[session.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part session.AggregatePart
			dir  *gen.OrderDirection
		}{
			{session.PartState, k.State}, {session.PartKind, k.SessionType}, {session.PartResourceGroup, k.ResourceGroupId},
			{session.PartProject, k.ProjectId}, {session.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(sessionapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[session.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[session.GroupField], res query.AggregateResult) gen.SessionAggregate {
	out := gen.SessionAggregate{
		Total:  gen.SessionAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.SessionAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.SessionAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[session.GroupField], keys []query.GroupKey) gen.SessionGroupKey {
	var out gen.SessionGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case session.GroupState:
			out.State = textKey(k)
		case session.GroupKind:
			out.SessionType = textKey(k)
		case session.GroupResourceGroup:
			out.ResourceGroupId = uuidKey(k)
		case session.GroupProject:
			out.ProjectId = uuidKey(k)
		}
	}
	return out
}

func textKey(k query.GroupKey) patch.Value[string] {
	if k.Text == nil {
		return patch.Null[string]()
	}
	return patch.Set(*k.Text)
}

func uuidKey(k query.GroupKey) patch.Value[string] {
	if k.UUID == nil {
		return patch.Null[string]()
	}
	return patch.Set(k.UUID.String())
}
