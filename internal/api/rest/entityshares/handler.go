package entitysharesrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/api/rest/entityshares/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops entityshareapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops entityshareapi.Ops, v *validate.Validator) {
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

func shareID(id uuid.UUID) entity.EntityShareID { return entity.NewID[entity.EntityShareKind](id) }

// CreateEntityShare offers a share.
func (h *Handler) CreateEntityShare(ctx context.Context, req gen.CreateEntityShareRequestObject) (gen.CreateEntityShareResponseObject, error) {
	b := req.Body
	var names []string
	if b.Permissions != nil {
		for _, p := range *b.Permissions {
			names = append(names, string(p))
		}
	}
	mask, err := entityshare.CapOf(names)
	if err != nil {
		return nil, err
	}
	in := entityshare.CreateInput{
		Target:    entity.RuntimeID{Type: entity.Type(b.TargetEntityType), UUID: b.TargetEntityId},
		Cap:       mask,
		ExpiresAt: b.ExpiresAt,
	}
	if b.Recipient.UserId != nil {
		id := entity.NewID[entity.UserKind](*b.Recipient.UserId)
		in.Recipient.User = &id
	}
	if b.Recipient.ProjectId != nil {
		id := entity.NewID[entity.ProjectKind](*b.Recipient.ProjectId)
		in.Recipient.Project = &id
	}
	in.Recipient.Email = b.Recipient.Email
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.CreateEntityShare201JSONResponse(out), nil
}

// GetEntityShare reads one share.
func (h *Handler) GetEntityShare(ctx context.Context, req gen.GetEntityShareRequestObject) (gen.GetEntityShareResponseObject, error) {
	v, err := h.ops.Get(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.GetEntityShare200JSONResponse(out), nil
}

// AcceptEntityShare accepts an offer.
func (h *Handler) AcceptEntityShare(ctx context.Context, req gen.AcceptEntityShareRequestObject) (gen.AcceptEntityShareResponseObject, error) {
	v, err := h.ops.Accept(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.AcceptEntityShare200JSONResponse(out), nil
}

// RejectEntityShare rejects an offer.
func (h *Handler) RejectEntityShare(ctx context.Context, req gen.RejectEntityShareRequestObject) (gen.RejectEntityShareResponseObject, error) {
	v, err := h.ops.Reject(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.RejectEntityShare200JSONResponse(out), nil
}

// LeaveEntityShare gives an accepted share back.
func (h *Handler) LeaveEntityShare(ctx context.Context, req gen.LeaveEntityShareRequestObject) (gen.LeaveEntityShareResponseObject, error) {
	v, err := h.ops.Leave(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.LeaveEntityShare200JSONResponse(out), nil
}

// CancelEntityShare cancels a pending offer.
func (h *Handler) CancelEntityShare(ctx context.Context, req gen.CancelEntityShareRequestObject) (gen.CancelEntityShareResponseObject, error) {
	v, err := h.ops.Cancel(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.CancelEntityShare200JSONResponse(out), nil
}

// RevokeEntityShare takes an accepted share back.
func (h *Handler) RevokeEntityShare(ctx context.Context, req gen.RevokeEntityShareRequestObject) (gen.RevokeEntityShareResponseObject, error) {
	v, err := h.ops.Revoke(ctx, shareID(req.EntityShareId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.RevokeEntityShare200JSONResponse(out), nil
}

// ScopedSearchEntityShares reads one page of the shares of the scope.
func (h *Handler) ScopedSearchEntityShares(ctx context.Context, req gen.ScopedSearchEntitySharesRequestObject) (gen.ScopedSearchEntitySharesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, entityshare.ScopedSearchInput{Scope: scopeOf(b.Scope), SearchInput: in})
	if err != nil {
		return nil, err
	}
	out, err := page(res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchEntityShares200JSONResponse(out), nil
}

// MySearchEntityShares reads one page of the shares the caller offered or received.
func (h *Handler) MySearchEntityShares(ctx context.Context, req gen.MySearchEntitySharesRequestObject) (gen.MySearchEntitySharesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	my := entityshare.MySearchInput{SearchInput: in}
	if b.Sides != nil {
		for _, s := range *b.Sides {
			my.Sides = append(my.Sides, entityshare.Side(s))
		}
	}
	res, err := h.ops.MySearch(ctx, my)
	if err != nil {
		return nil, err
	}
	out, err := page(res)
	if err != nil {
		return nil, err
	}
	return gen.MySearchEntityShares200JSONResponse(out), nil
}

func scopeOf(s gen.EntityShareScope) entityshare.Scope {
	var out entityshare.Scope
	if s.RecipientUserIds != nil {
		for _, id := range *s.RecipientUserIds {
			out.RecipientUsers = append(out.RecipientUsers, entity.NewID[entity.UserKind](id))
		}
	}
	if s.RecipientProjectIds != nil {
		for _, id := range *s.RecipientProjectIds {
			out.RecipientProjects = append(out.RecipientProjects, entity.NewID[entity.ProjectKind](id))
		}
	}
	if s.SharerUserIds != nil {
		for _, id := range *s.SharerUserIds {
			out.Sharers = append(out.Sharers, entity.NewID[entity.UserKind](id))
		}
	}
	if s.Targets != nil {
		for _, t := range *s.Targets {
			out.Targets = append(out.Targets, entity.RuntimeID{Type: entity.Type(t.EntityType), UUID: t.EntityId})
		}
	}
	return out
}

func searchInput(limit, offset *int, order *[]gen.EntityShareOrderBy, filter *gen.ScopedEntityShareFilter) (entityshare.SearchInput, error) {
	var in entityshare.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if filter != nil {
		if in.Filter, err = scopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(v entityshare.EntityShare) (gen.EntityShare, error) {
	out := gen.EntityShare{
		Id: v.ID.UUID(), TargetEntityType: string(v.Target.Type), TargetEntityId: v.Target.UUID,
		TargetName: v.TargetName, RecipientEmail: v.RecipientEmail, Status: gen.EntityShareStatus(v.Status), ExpiresAt: v.ExpiresAt,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, Permissions: make([]gen.PermissionBit, 0),
	}
	if v.SharerUserID != nil {
		id := v.SharerUserID.UUID()
		out.SharerUserId = &id
	}
	if v.Recipient != nil {
		t, id := string(v.Recipient.Type), v.Recipient.UUID
		out.RecipientEntityType, out.RecipientEntityId = &t, &id
	}
	for _, b := range v.Permissions() {
		name, err := permissionapi.BitName(b)
		if err != nil {
			return gen.EntityShare{}, err
		}
		out.Permissions = append(out.Permissions, gen.PermissionBit(name))
	}
	return out, nil
}

func page(res query.Result[entityshare.EntityShare]) (gen.EntitySharePage, error) {
	out := gen.EntitySharePage{Items: make([]gen.EntityShare, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		item, err := response(v)
		if err != nil {
			return gen.EntitySharePage{}, err
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func orders(keys []gen.EntityShareOrderBy) ([]query.Order[entityshare.OrderField], error) {
	out := make([]query.Order[entityshare.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			d, err := restfilter.Direction(entityshareapi.InvalidFilter, *k.CreatedAt)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[entityshare.OrderField]{Field: entityshare.OrderCreatedAt, Direction: d})
		case k.UpdatedAt != nil:
			d, err := restfilter.Direction(entityshareapi.InvalidFilter, *k.UpdatedAt)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[entityshare.OrderField]{Field: entityshare.OrderUpdatedAt, Direction: d})
		}
	}
	return out, nil
}
