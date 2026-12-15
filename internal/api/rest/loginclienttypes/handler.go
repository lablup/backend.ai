package loginclienttypesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/loginclienttypeapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/loginclienttypes/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops loginclienttypeapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops loginclienttypeapi.Ops, v *validate.Validator) {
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

// AdminCreateLoginClientType creates a login client type.
func (h *Handler) AdminCreateLoginClientType(ctx context.Context, req gen.AdminCreateLoginClientTypeRequestObject) (gen.AdminCreateLoginClientTypeResponseObject, error) {
	v, err := h.ops.Create(ctx, loginclienttype.CreateInput{Name: req.Body.Name, Description: req.Body.Description})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateLoginClientType201JSONResponse(response(v)), nil
}

// GetLoginClientType reads one login client type.
func (h *Handler) GetLoginClientType(ctx context.Context, req gen.GetLoginClientTypeRequestObject) (gen.GetLoginClientTypeResponseObject, error) {
	v, err := h.ops.Get(ctx, typeID(req.LoginClientTypeId))
	if err != nil {
		return nil, err
	}
	return gen.GetLoginClientType200JSONResponse(response(v)), nil
}

// PublicSearchLoginClientTypes reads one page of login client types for any account.
func (h *Handler) PublicSearchLoginClientTypes(ctx context.Context, req gen.PublicSearchLoginClientTypesRequestObject) (gen.PublicSearchLoginClientTypesResponseObject, error) {
	var in loginclienttype.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = publicInput(*b); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchLoginClientTypes200JSONResponse(pageOf(res)), nil
}

// AdminSearchLoginClientTypes reads one page of login client types.
func (h *Handler) AdminSearchLoginClientTypes(ctx context.Context, req gen.AdminSearchLoginClientTypesRequestObject) (gen.AdminSearchLoginClientTypesResponseObject, error) {
	var in loginclienttype.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchLoginClientTypes200JSONResponse(pageOf(res)), nil
}

// UpdateLoginClientType changes the fields sent.
func (h *Handler) UpdateLoginClientType(ctx context.Context, req gen.UpdateLoginClientTypeRequestObject) (gen.UpdateLoginClientTypeResponseObject, error) {
	v, err := h.ops.Update(ctx, typeID(req.LoginClientTypeId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateLoginClientType200JSONResponse(response(v)), nil
}

// PurgeLoginClientType deletes a login client type.
func (h *Handler) PurgeLoginClientType(ctx context.Context, req gen.PurgeLoginClientTypeRequestObject) (gen.PurgeLoginClientTypeResponseObject, error) {
	v, err := h.ops.Purge(ctx, typeID(req.LoginClientTypeId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeLoginClientType200JSONResponse(response(v)), nil
}

// PartialBulkUpdateLoginClientType updates each login client type of the items.
func (h *Handler) PartialBulkUpdateLoginClientType(ctx context.Context, req gen.PartialBulkUpdateLoginClientTypeRequestObject) (gen.PartialBulkUpdateLoginClientTypeResponseObject, error) {
	items := make([]loginclienttype.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = loginclienttype.UpdateItem{ID: typeID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateLoginClientType200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeLoginClientType deletes each login client type of the ids.
func (h *Handler) PartialBulkPurgeLoginClientType(ctx context.Context, req gen.PartialBulkPurgeLoginClientTypeRequestObject) (gen.PartialBulkPurgeLoginClientTypeResponseObject, error) {
	ids := make([]entity.LoginClientTypeID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = typeID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeLoginClientType200JSONResponse(payload(res)), nil
}

func typeID(id openapi_types.UUID) entity.LoginClientTypeID {
	return entity.NewID[entity.LoginClientTypeKind](id)
}

func updateInput(b gen.UpdateLoginClientTypeInput) loginclienttype.UpdateInput {
	var in loginclienttype.UpdateInput
	if b.Name != nil {
		in.Name = patchSet(*b.Name)
	}
	in.Description = b.Description
	return in
}

func response(v loginclienttype.LoginClientType) gen.LoginClientType {
	return gen.LoginClientType{Id: v.ID.UUID(), Name: v.Name, Description: v.Description, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func pageOf(res query.Result[loginclienttype.LoginClientType]) gen.LoginClientTypePage {
	out := gen.LoginClientTypePage{Items: make([]gen.LoginClientType, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.LoginClientTypeID, loginclienttype.LoginClientType]) gen.PartialBulkLoginClientTypePayload {
	out := gen.PartialBulkLoginClientTypePayload{
		Successes: make([]gen.LoginClientType, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: loginclienttypeapi.FailureMessage(f.Err)})
	}
	return out
}

// publicInput converts the body of the public search, whose filter has no AND, OR, NOT or labels.
func publicInput(b gen.PublicSearchLoginClientTypesInput) (loginclienttype.SearchInput, error) {
	var in loginclienttype.SearchInput
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if b.Filter != nil {
		if in.Filter, err = baseFilter(*b.Filter); err != nil {
			return in, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}

func orders(keys []gen.LoginClientTypeOrderBy) ([]query.Order[loginclienttype.OrderField], error) {
	out := make([]query.Order[loginclienttype.OrderField], 0, len(keys))
	for _, k := range keys {
		var field loginclienttype.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = loginclienttype.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = loginclienttype.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = loginclienttype.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(loginclienttypeapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[loginclienttype.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func patchSet(v string) patch.Value[string] { return patch.Set(v) }
