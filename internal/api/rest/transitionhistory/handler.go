package transitionhistoryrest

import (
	"context"
	"net/http"
	"slices"

	"github.com/lablup/backend.ai/internal/api/historyapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/transitionhistory/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops historyapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops historyapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchTransitionHistoryCursor reads one page of the records of every target.
func (h *Handler) AdminSearchTransitionHistoryCursor(ctx context.Context, req gen.AdminSearchTransitionHistoryCursorRequestObject) (gen.AdminSearchTransitionHistoryCursorResponseObject, error) {
	var in history.CursorSearchInput
	if b := req.Body; b != nil {
		in.After, in.Limit = b.After, b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	page, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := connection(page)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchTransitionHistoryCursor200JSONResponse(out), nil
}

// ScopedSearchTransitionHistoryCursor reads one page of the records of one target.
func (h *Handler) ScopedSearchTransitionHistoryCursor(ctx context.Context, req gen.ScopedSearchTransitionHistoryCursorRequestObject) (gen.ScopedSearchTransitionHistoryCursorResponseObject, error) {
	b := req.Body
	in := history.CursorSearchInput{After: b.After, Limit: b.Limit}
	if b.Filter != nil {
		f, err := scopedFilter(*b.Filter)
		if err != nil {
			return nil, err
		}
		in.Filter = f
	}
	page, err := h.ops.ScopedCursorSearch(ctx, targets(b.Target), in)
	if err != nil {
		return nil, err
	}
	out, err := connection(page)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchTransitionHistoryCursor200JSONResponse(out), nil
}

func connection(p history.CursorPage) (gen.TransitionHistoryConnection, error) {
	out := gen.TransitionHistoryConnection{
		Edges:    make([]gen.TransitionHistoryEdge, 0, len(p.Items)),
		PageInfo: gen.PageInfo{HasNextPage: p.HasNext},
	}
	for _, it := range p.Items {
		node, err := record(it.Record)
		if err != nil {
			return gen.TransitionHistoryConnection{}, err
		}
		out.Edges = append(out.Edges, gen.TransitionHistoryEdge{Node: node, Cursor: it.Cursor})
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out, nil
}

func record(r history.Record) (gen.TransitionHistory, error) {
	out := gen.TransitionHistory{
		Id:         r.ID.UUID(),
		TargetType: string(r.TargetType),
		TargetId:   r.TargetID,
		Category:   gen.TransitionHistoryCategory(r.Category),
		FromState:  r.FromState,
		ToState:    r.ToState,
		Phase:      r.Phase,
		Result:     gen.TransitionHistoryResult(r.Result),
		ErrorCode:  r.ErrorCode,
		Message:    r.Message,
		Attempts:   r.Attempts,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
	out.Actor = new(gen.TransitionHistoryActor)
	if err := setActor(out.Actor, r); err != nil {
		return gen.TransitionHistory{}, errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.Internal).WithMsg("the actor of a record is not encoded")
	}
	return out, nil
}

// setActor sets the user actor of a record made by a user and the worker actor of any
// other record.
func setActor(dst *gen.TransitionHistoryActor, r history.Record) error {
	if r.ActorType == history.ActorUser && r.ActorID != nil {
		return dst.FromTransitionHistoryUserActor(gen.TransitionHistoryUserActor{Type: gen.User, UserId: *r.ActorID})
	}
	return dst.FromTransitionHistoryWorkerActor(gen.TransitionHistoryWorkerActor{Type: gen.Worker})
}

func globalFilter(f gen.AdminTransitionHistoryFilter) (history.Filter, error) {
	out, err := baseFilter(gen.TransitionHistoryFilter{
		ActorId: f.ActorId, ActorType: f.ActorType, Category: f.Category, CreatedAt: f.CreatedAt, FromState: f.FromState,
		Result: f.Result, TargetId: f.TargetId, TargetType: f.TargetType, ToState: f.ToState,
	})
	if err != nil {
		return history.Filter{}, err
	}
	if out.And, err = nested(f.AND, globalFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Or, err = nested(f.OR, globalFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Not, err = nested(f.NOT, globalFilter); err != nil {
		return history.Filter{}, err
	}
	return out, nil
}

func scopedFilter(f gen.ScopedTransitionHistoryFilter) (history.Filter, error) {
	out, err := baseFilter(gen.TransitionHistoryFilter{
		ActorId: f.ActorId, ActorType: f.ActorType, Category: f.Category, CreatedAt: f.CreatedAt, FromState: f.FromState,
		Result: f.Result, TargetId: f.TargetId, TargetType: f.TargetType, ToState: f.ToState,
	})
	if err != nil {
		return history.Filter{}, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return history.Filter{}, err
	}
	if out.Not, err = nested(f.NOT, scopedFilter); err != nil {
		return history.Filter{}, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested[F any](list *[]F, convert func(F) (history.Filter, error)) ([]history.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]history.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// baseFilter converts the fields of the entity.
func baseFilter(f gen.TransitionHistoryFilter) (history.Filter, error) {
	var out history.Filter
	var err error
	if out.TargetType, err = stringFilter(f.TargetType); err != nil {
		return out, err
	}
	if out.FromState, err = stringFilter(f.FromState); err != nil {
		return out, err
	}
	if out.ToState, err = stringFilter(f.ToState); err != nil {
		return out, err
	}
	out.TargetID, out.ActorID = uuidFilter(f.TargetId), uuidFilter(f.ActorId)
	if t := f.ActorType; t != nil {
		out.ActorType = enumFilter[gen.TransitionHistoryActorType, history.ActorType](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	if c := f.Category; c != nil {
		if c.Equals != nil && *c.Equals == gen.ObservedState || c.In != nil && slices.Contains(*c.In, gen.ObservedState) {
			return out, errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.NotImplemented).WithMsg("the observed_state records are not implemented")
		}
		out.Category = enumFilter[gen.TransitionHistoryCategory, history.Category](c.Equals, c.NotEquals, c.In, c.NotIn)
	}
	if r := f.Result; r != nil {
		out.Result = enumFilter[gen.TransitionHistoryResult, history.Result](r.Equals, r.NotEquals, r.In, r.NotIn)
	}
	if f.CreatedAt != nil {
		out.CreatedAt = &query.TimeFilter{Before: f.CreatedAt.Before, After: f.CreatedAt.After, Equals: f.CreatedAt.Equals, NotEquals: f.CreatedAt.NotEquals}
	}
	return out, nil
}

// enumFilter converts the operators of a generated enum filter to the filter of the domain
// type D.
func enumFilter[G, D ~string](equals, notEquals *G, in, notIn *[]G) *query.EnumFilter[D] {
	out := &query.EnumFilter[D]{}
	if equals != nil {
		v := D(*equals)
		out.Equals = &v
	}
	if notEquals != nil {
		v := D(*notEquals)
		out.NotEquals = &v
	}
	if in != nil {
		out.In = convertAll[G, D](*in)
	}
	if notIn != nil {
		out.NotIn = convertAll[G, D](*notIn)
	}
	return out
}

func convertAll[G, D ~string](vs []G) []D {
	out := make([]D, len(vs))
	for i, v := range vs {
		out[i] = D(v)
	}
	return out
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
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

// targets returns the target of the request as the one scope of the store search.
func targets(t gen.TransitionHistoryTargetInput) []history.Target {
	return []history.Target{{Type: entity.Type(t.Type), ID: t.Id}}
}
