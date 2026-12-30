package ingressgatewaysrest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lablup/backend.ai/internal/api/ingressgatewayapi"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgateways/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressgatewayapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressgatewayapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
		Middlewares:      []gen.MiddlewareFunc{rejectFixedFields},
	})
}

// rejectFixedFields answers 400 to an update body that names the ingress gateway group or the execution
// environment. The decoder of the strict server drops a field its input does not have, so the
// update would pass as if the value had changed. GraphQL rejects it while the request is parsed,
// with the same code.
func rejectFixedFields(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			problem.RequestError(w, r, err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		// The decoder reads the first value, as the strict server does, which reports a body
		// that is not an object.
		var fields map[string]json.RawMessage
		if json.NewDecoder(bytes.NewReader(body)).Decode(&fields) == nil {
			for name := range fields {
				if strings.EqualFold(name, "ingress_gateway_group_id") || strings.EqualFold(name, "execution_environment_id") {
					problem.RequestError(w, r, errors.New("the ingress gateway group and the execution environment of an ingress gateway do not change"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// AdminCreateIngressGateway creates an ingress gateway.
func (h *Handler) AdminCreateIngressGateway(ctx context.Context, req gen.AdminCreateIngressGatewayRequestObject) (gen.AdminCreateIngressGatewayResponseObject, error) {
	v, err := h.ops.Create(ctx, createInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateIngressGateway201JSONResponse(response(v)), nil
}

// GetIngressGateway reads one ingress gateway.
func (h *Handler) GetIngressGateway(ctx context.Context, req gen.GetIngressGatewayRequestObject) (gen.GetIngressGatewayResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[ingressgatewayid.Kind](req.IngressGatewayId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngressGateway200JSONResponse(response(v)), nil
}

// UpdateIngressGateway changes the fields sent.
func (h *Handler) UpdateIngressGateway(ctx context.Context, req gen.UpdateIngressGatewayRequestObject) (gen.UpdateIngressGatewayResponseObject, error) {
	v, err := h.ops.Update(ctx, entity.NewID[ingressgatewayid.Kind](req.IngressGatewayId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateIngressGateway200JSONResponse(response(v)), nil
}

// PurgeIngressGateway deletes an ingress gateway.
func (h *Handler) PurgeIngressGateway(ctx context.Context, req gen.PurgeIngressGatewayRequestObject) (gen.PurgeIngressGatewayResponseObject, error) {
	v, err := h.ops.Purge(ctx, entity.NewID[ingressgatewayid.Kind](req.IngressGatewayId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngressGateway200JSONResponse(response(v)), nil
}

// updateInput converts an update body: a field left out stays.
func updateInput(b gen.UpdateIngressGatewayInput) ingressgateway.UpdateInput {
	in := ingressgateway.UpdateInput{Kind: b.Kind}
	if b.Settings != nil {
		in.Settings = *b.Settings
	}
	if g := b.Gateway; g != nil {
		in.Gateway = &ingressgateway.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	return in
}

func createInput(b gen.CreateIngressGatewayInput) ingressgateway.CreateInput {
	in := ingressgateway.CreateInput{
		IngressGatewayGroupID:  entity.NewID[ingressgatewaygroupid.Kind](b.IngressGatewayGroupId),
		ExecutionEnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](b.ExecutionEnvironmentId),
		Kind:                   b.Kind,
	}
	if b.Settings != nil {
		in.Settings = *b.Settings
	}
	if g := b.Gateway; g != nil {
		in.Gateway = &ingressgateway.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	return in
}

func response(v ingressgateway.IngressGateway) gen.IngressGateway {
	out := gen.IngressGateway{
		Id:                     v.ID.UUID(),
		IngressGatewayGroupId:  v.IngressGatewayGroupID.UUID(),
		ExecutionEnvironmentId: v.ExecutionEnvironmentID.UUID(),
		Kind:                   string(v.Kind),
		Settings:               v.Settings.JSON(),
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
	}
	if g := v.Gateway; g != nil {
		out.Gateway = &gen.KubernetesGateway{Namespace: g.Namespace, Name: g.Name}
	}
	if a := v.Auth; a != nil {
		state := gen.IngressGatewayAuthState(a.State)
		out.AuthState = &state
		if a.Reason != "" {
			out.AuthFailureReason = &a.Reason
		}
	}
	return out
}
