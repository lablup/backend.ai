package retentionpoliciesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/retentionpolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/retentionpolicyapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops retentionpolicyapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops retentionpolicyapi.Ops, v *validate.Validator) {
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

// AdminCreateRetentionPolicy creates a policy.
func (h *Handler) AdminCreateRetentionPolicy(ctx context.Context, req gen.AdminCreateRetentionPolicyRequestObject) (gen.AdminCreateRetentionPolicyResponseObject, error) {
	b := req.Body
	v, err := h.ops.Create(ctx, retentionpolicy.CreateInput{
		Category: retentionpolicy.Category(b.Category), RetentionPeriodDays: b.RetentionPeriodDays, Enabled: b.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateRetentionPolicy201JSONResponse(response(v)), nil
}

// GetRetentionPolicy reads one policy.
func (h *Handler) GetRetentionPolicy(ctx context.Context, req gen.GetRetentionPolicyRequestObject) (gen.GetRetentionPolicyResponseObject, error) {
	v, err := h.ops.Get(ctx, policyID(req.RetentionPolicyId))
	if err != nil {
		return nil, err
	}
	return gen.GetRetentionPolicy200JSONResponse(response(v)), nil
}

// AdminSearchRetentionPolicies reads one page of policies.
func (h *Handler) AdminSearchRetentionPolicies(ctx context.Context, req gen.AdminSearchRetentionPoliciesRequestObject) (gen.AdminSearchRetentionPoliciesResponseObject, error) {
	var in retentionpolicy.SearchInput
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
	return gen.AdminSearchRetentionPolicies200JSONResponse(pageOf(res)), nil
}

// UpdateRetentionPolicy changes the fields sent.
func (h *Handler) UpdateRetentionPolicy(ctx context.Context, req gen.UpdateRetentionPolicyRequestObject) (gen.UpdateRetentionPolicyResponseObject, error) {
	v, err := h.ops.Update(ctx, policyID(req.RetentionPolicyId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateRetentionPolicy200JSONResponse(response(v)), nil
}

// PartialBulkUpdateRetentionPolicy updates each policy of the items.
func (h *Handler) PartialBulkUpdateRetentionPolicy(ctx context.Context, req gen.PartialBulkUpdateRetentionPolicyRequestObject) (gen.PartialBulkUpdateRetentionPolicyResponseObject, error) {
	items := make([]retentionpolicy.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = retentionpolicy.UpdateItem{ID: policyID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRetentionPolicy200JSONResponse(payload(res)), nil
}

// PurgeRetentionPolicy deletes a policy.
func (h *Handler) PurgeRetentionPolicy(ctx context.Context, req gen.PurgeRetentionPolicyRequestObject) (gen.PurgeRetentionPolicyResponseObject, error) {
	v, err := h.ops.Purge(ctx, policyID(req.RetentionPolicyId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRetentionPolicy200JSONResponse(response(v)), nil
}

// PartialBulkPurgeRetentionPolicy deletes each policy of the ids.
func (h *Handler) PartialBulkPurgeRetentionPolicy(ctx context.Context, req gen.PartialBulkPurgeRetentionPolicyRequestObject) (gen.PartialBulkPurgeRetentionPolicyResponseObject, error) {
	ids := make([]entity.RetentionPolicyID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = policyID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRetentionPolicy200JSONResponse(payload(res)), nil
}

func policyID(id openapi_types.UUID) entity.RetentionPolicyID {
	return entity.NewID[entity.RetentionPolicyKind](id)
}

func updateInput(b gen.UpdateRetentionPolicyInput) retentionpolicy.UpdateInput {
	return retentionpolicy.UpdateInput{RetentionPeriodDays: b.RetentionPeriodDays, Enabled: b.Enabled}
}

func response(v retentionpolicy.Policy) gen.RetentionPolicy {
	return gen.RetentionPolicy{
		Id: v.ID.UUID(), Category: gen.RetentionCategory(v.Category), RetentionPeriodDays: v.RetentionPeriodDays,
		Enabled: v.Enabled, LastSweptAt: v.LastSweptAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func pageOf(res query.Result[retentionpolicy.Policy]) gen.RetentionPolicyPage {
	out := gen.RetentionPolicyPage{Items: make([]gen.RetentionPolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.RetentionPolicyID, retentionpolicy.Policy]) gen.PartialBulkRetentionPolicyPayload {
	out := gen.PartialBulkRetentionPolicyPayload{
		Successes: make([]gen.RetentionPolicy, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: retentionpolicyapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.RetentionPolicyOrderBy) ([]query.Order[retentionpolicy.OrderField], error) {
	out := make([]query.Order[retentionpolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		var field retentionpolicy.OrderField
		var dir gen.OrderDirection
		switch {
		case k.Category != nil:
			field, dir = retentionpolicy.OrderCategory, *k.Category
		case k.CreatedAt != nil:
			field, dir = retentionpolicy.OrderCreatedAt, *k.CreatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(retentionpolicyapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[retentionpolicy.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
