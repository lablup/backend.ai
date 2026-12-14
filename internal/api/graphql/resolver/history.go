package resolver

import (
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/historyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// historyConnection turns a page into the connection. An edge has no node when the search
// skipped the rows.
func historyConnection(p history.CursorPage, skip query.Skip) *gen.TransitionHistoryConnection {
	out := &gen.TransitionHistoryConnection{
		Edges:    make([]*gen.TransitionHistoryEdge, 0, len(p.Items)),
		PageInfo: &gen.PageInfo{HasNextPage: p.HasNext},
	}
	for _, it := range p.Items {
		edge := &gen.TransitionHistoryEdge{Cursor: it.Cursor}
		if !skip.Items {
			edge.Node = historyRecord(it.Record)
		}
		out.Edges = append(out.Edges, edge)
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

// historyPage turns the result of an offset search into the page. A page that skipped the rows
// has no item.
func historyPage(res query.Result[history.Record]) *gen.TransitionHistoryPage {
	out := &gen.TransitionHistoryPage{Items: make([]*gen.TransitionHistory, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, historyRecord(r))
	}
	return out
}

func historyRecord(r history.Record) *gen.TransitionHistory {
	out := &gen.TransitionHistory{
		ID:         r.ID.UUID(),
		TargetType: string(r.TargetType),
		TargetID:   r.TargetID,
		Category:   gen.TransitionHistoryCategory(strings.ToUpper(string(r.Category))),
		FromState:  r.FromState,
		ToState:    r.ToState,
		Phase:      r.Phase,
		Result:     gen.TransitionHistoryResult(strings.ToUpper(string(r.Result))),
		ErrorCode:  r.ErrorCode,
		Message:    r.Message,
		Attempts:   r.Attempts,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
	out.Actor = historyActor(r)
	return out
}

// historyActor returns the user actor of a record made by a user and the worker actor
// of any other record.
func historyActor(r history.Record) gen.TransitionHistoryActor {
	if r.ActorType == history.ActorUser && r.ActorID != nil {
		return gen.TransitionHistoryUserActor{Type: gen.TransitionHistoryActorTypeUser, UserID: *r.ActorID}
	}
	return gen.TransitionHistoryWorkerActor{Type: gen.TransitionHistoryActorTypeWorker}
}

func globalHistoryFilter(f gen.AdminTransitionHistoryFilter) (history.Filter, error) {
	out, err := baseHistoryFilter(gen.TransitionHistoryFilter{
		TargetType: f.TargetType, TargetID: f.TargetID, Category: f.Category, FromState: f.FromState,
		ToState: f.ToState, ActorType: f.ActorType, ActorID: f.ActorID, Result: f.Result, CreatedAt: f.CreatedAt,
	})
	if err != nil {
		return history.Filter{}, err
	}
	if out.And, err = nestedHistoryFilters(f.And, globalHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Or, err = nestedHistoryFilters(f.Or, globalHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Not, err = nestedHistoryFilters(f.Not, globalHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	return out, nil
}

func scopedHistoryFilter(f gen.ScopedTransitionHistoryFilter) (history.Filter, error) {
	out, err := baseHistoryFilter(gen.TransitionHistoryFilter{
		TargetType: f.TargetType, TargetID: f.TargetID, Category: f.Category, FromState: f.FromState,
		ToState: f.ToState, ActorType: f.ActorType, ActorID: f.ActorID, Result: f.Result, CreatedAt: f.CreatedAt,
	})
	if err != nil {
		return history.Filter{}, err
	}
	if out.And, err = nestedHistoryFilters(f.And, scopedHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Or, err = nestedHistoryFilters(f.Or, scopedHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Not, err = nestedHistoryFilters(f.Not, scopedHistoryFilter); err != nil {
		return history.Filter{}, err
	}
	return out, nil
}

// nestedHistoryFilters converts the list of a nested filter; a nil list is nil.
func nestedHistoryFilters[F any](list []*F, convert func(F) (history.Filter, error)) ([]history.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]history.Filter, len(list))
	for i, f := range list {
		c, err := convert(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseHistoryFilter(f gen.TransitionHistoryFilter) (history.Filter, error) {
	var out history.Filter
	var err error
	if out.TargetType, err = historyStringFilter(f.TargetType); err != nil {
		return out, err
	}
	if out.FromState, err = historyStringFilter(f.FromState); err != nil {
		return out, err
	}
	if out.ToState, err = historyStringFilter(f.ToState); err != nil {
		return out, err
	}
	out.TargetID, out.ActorID = historyUUIDFilter(f.TargetID), historyUUIDFilter(f.ActorID)
	if t := f.ActorType; t != nil {
		out.ActorType = historyEnumFilter[gen.TransitionHistoryActorType, history.ActorType](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	if c := f.Category; c != nil {
		if c.Equals != nil && *c.Equals == gen.TransitionHistoryCategoryObservedState || slices.Contains(c.In, gen.TransitionHistoryCategoryObservedState) {
			return out, errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.NotImplemented).WithMsg("the observed_state records are not implemented")
		}
		out.Category = historyEnumFilter[gen.TransitionHistoryCategory, history.Category](c.Equals, c.NotEquals, c.In, c.NotIn)
	}
	if r := f.Result; r != nil {
		out.Result = historyEnumFilter[gen.TransitionHistoryResult, history.Result](r.Equals, r.NotEquals, r.In, r.NotIn)
	}
	if t := f.CreatedAt; t != nil {
		out.CreatedAt = &query.TimeFilter{Before: t.Before, After: t.After, Equals: t.Equals, NotEquals: t.NotEquals}
	}
	return out, nil
}

// historyEnumFilter converts the operators of a generated enum filter to the filter of the
// domain type D, whose values are the lower case of the GraphQL values.
func historyEnumFilter[G, D ~string](equals, notEquals *G, in, notIn []G) *query.EnumFilter[D] {
	value := func(v G) D { return D(strings.ToLower(string(v))) }
	values := func(vs []G) []D {
		out := make([]D, len(vs))
		for i, v := range vs {
			out[i] = value(v)
		}
		return out
	}
	out := &query.EnumFilter[D]{}
	if equals != nil {
		v := value(*equals)
		out.Equals = &v
	}
	if notEquals != nil {
		v := value(*notEquals)
		out.NotEquals = &v
	}
	if in != nil {
		out.In = values(in)
	}
	if notIn != nil {
		out.NotIn = values(notIn)
	}
	return out
}

func historyUUIDFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	return &query.UUIDFilter{Equals: f.Equals, In: f.In, NotEquals: f.NotEquals, NotIn: f.NotIn}
}

// historyStringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func historyStringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, historyapi.InvalidFilter(historyapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}

// historyTargets returns the target of the request as the one scope of the store search.
func historyTargets(t gen.TransitionHistoryTargetInput) []history.Target {
	return []history.Target{{Type: entity.Type(t.Type), ID: t.ID}}
}
