package clientipmaskingpoliciesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/clientipmaskingapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/clientipmaskingpolicies/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops clientipmaskingapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops clientipmaskingapi.Ops, v *validate.Validator) {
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

// AdminCreateClientIpMaskingPolicy creates a policy.
func (h *Handler) AdminCreateClientIpMaskingPolicy(ctx context.Context, req gen.AdminCreateClientIpMaskingPolicyRequestObject) (gen.AdminCreateClientIpMaskingPolicyResponseObject, error) {
	b := req.Body
	v, err := h.ops.Create(ctx, clientipmasking.CreateInput{
		TargetType: clientipmasking.Target(b.TargetType), Mode: clientipmasking.Mode(b.Mode),
		IPv4Prefix: b.Ipv4Prefix, IPv6Prefix: b.Ipv6Prefix,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateClientIpMaskingPolicy201JSONResponse(response(v)), nil
}

// GetClientIPMaskingPolicy reads one policy.
func (h *Handler) GetClientIPMaskingPolicy(ctx context.Context, req gen.GetClientIPMaskingPolicyRequestObject) (gen.GetClientIPMaskingPolicyResponseObject, error) {
	v, err := h.ops.Get(ctx, policyID(req.ClientIpMaskingPolicyId))
	if err != nil {
		return nil, err
	}
	return gen.GetClientIPMaskingPolicy200JSONResponse(response(v)), nil
}

// AdminSearchClientIPMaskingPolicies reads one page of policies.
func (h *Handler) AdminSearchClientIPMaskingPolicies(ctx context.Context, req gen.AdminSearchClientIPMaskingPoliciesRequestObject) (gen.AdminSearchClientIPMaskingPoliciesResponseObject, error) {
	var in clientipmasking.SearchInput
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
	return gen.AdminSearchClientIPMaskingPolicies200JSONResponse(pageOf(res)), nil
}

// UpdateClientIpMaskingPolicy changes the fields sent.
func (h *Handler) UpdateClientIpMaskingPolicy(ctx context.Context, req gen.UpdateClientIpMaskingPolicyRequestObject) (gen.UpdateClientIpMaskingPolicyResponseObject, error) {
	v, err := h.ops.Update(ctx, policyID(req.ClientIpMaskingPolicyId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateClientIpMaskingPolicy200JSONResponse(response(v)), nil
}

// PurgeClientIpMaskingPolicy deletes a policy.
func (h *Handler) PurgeClientIpMaskingPolicy(ctx context.Context, req gen.PurgeClientIpMaskingPolicyRequestObject) (gen.PurgeClientIpMaskingPolicyResponseObject, error) {
	v, err := h.ops.Purge(ctx, policyID(req.ClientIpMaskingPolicyId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeClientIpMaskingPolicy200JSONResponse(response(v)), nil
}

// PartialBulkPurgeClientIpMaskingPolicy deletes each policy of the ids.
func (h *Handler) PartialBulkPurgeClientIpMaskingPolicy(ctx context.Context, req gen.PartialBulkPurgeClientIpMaskingPolicyRequestObject) (gen.PartialBulkPurgeClientIpMaskingPolicyResponseObject, error) {
	ids := make([]entity.ClientIPMaskingPolicyID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = policyID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeClientIpMaskingPolicy200JSONResponse(payload(res)), nil
}

func policyID(id openapi_types.UUID) entity.ClientIPMaskingPolicyID {
	return entity.NewID[entity.ClientIPMaskingPolicyKind](id)
}

func updateInput(b gen.UpdateClientIPMaskingPolicyInput) clientipmasking.UpdateInput {
	var in clientipmasking.UpdateInput
	if b.Mode != nil {
		in.Mode = patch.Set(clientipmasking.Mode(*b.Mode))
	}
	in.IPv4Prefix, in.IPv6Prefix = b.Ipv4Prefix, b.Ipv6Prefix
	return in
}

func response(v clientipmasking.Policy) gen.ClientIPMaskingPolicy {
	return gen.ClientIPMaskingPolicy{
		Id: v.ID.UUID(), TargetType: gen.ClientIPMaskingTarget(v.TargetType), Mode: gen.ClientIPMaskingMode(v.Mode),
		Ipv4Prefix: v.IPv4Prefix, Ipv6Prefix: v.IPv6Prefix, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func pageOf(res query.Result[clientipmasking.Policy]) gen.ClientIPMaskingPolicyPage {
	out := gen.ClientIPMaskingPolicyPage{Items: make([]gen.ClientIPMaskingPolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.ClientIPMaskingPolicyID, clientipmasking.Policy]) gen.PartialBulkClientIPMaskingPolicyPayload {
	out := gen.PartialBulkClientIPMaskingPolicyPayload{
		Successes: make([]gen.ClientIPMaskingPolicy, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: clientipmaskingapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.ClientIPMaskingPolicyOrderBy) ([]query.Order[clientipmasking.OrderField], error) {
	out := make([]query.Order[clientipmasking.OrderField], 0, len(keys))
	for _, k := range keys {
		var field clientipmasking.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = clientipmasking.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = clientipmasking.OrderUpdatedAt, *k.UpdatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(clientipmaskingapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[clientipmasking.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
