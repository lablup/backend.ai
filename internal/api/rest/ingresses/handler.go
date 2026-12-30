package ingressesrest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lablup/backend.ai/internal/api/ingressapi"
	"github.com/lablup/backend.ai/internal/api/rest/ingresses/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressapi.Ops, v *validate.Validator) {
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

// rejectFixedFields answers 400 to an update body that names the ingress group or the execution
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
				if strings.EqualFold(name, "ingress_group_id") || strings.EqualFold(name, "execution_environment_id") {
					problem.RequestError(w, r, errors.New("the ingress group and the execution environment of an ingress do not change"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// AdminCreateIngress creates an ingress.
func (h *Handler) AdminCreateIngress(ctx context.Context, req gen.AdminCreateIngressRequestObject) (gen.AdminCreateIngressResponseObject, error) {
	v, err := h.ops.Create(ctx, createInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateIngress201JSONResponse(response(v)), nil
}

// GetIngress reads one ingress.
func (h *Handler) GetIngress(ctx context.Context, req gen.GetIngressRequestObject) (gen.GetIngressResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[ingressid.Kind](req.IngressId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngress200JSONResponse(response(v)), nil
}

// UpdateIngress changes the fields sent.
func (h *Handler) UpdateIngress(ctx context.Context, req gen.UpdateIngressRequestObject) (gen.UpdateIngressResponseObject, error) {
	v, err := h.ops.Update(ctx, entity.NewID[ingressid.Kind](req.IngressId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateIngress200JSONResponse(response(v)), nil
}

// PurgeIngress deletes an ingress.
func (h *Handler) PurgeIngress(ctx context.Context, req gen.PurgeIngressRequestObject) (gen.PurgeIngressResponseObject, error) {
	v, err := h.ops.Purge(ctx, entity.NewID[ingressid.Kind](req.IngressId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngress200JSONResponse(response(v)), nil
}

// updateInput converts an update body: a field left out stays.
func updateInput(b gen.UpdateIngressInput) ingress.UpdateInput {
	in := ingress.UpdateInput{Kind: b.Kind}
	if b.Settings != nil {
		in.Settings = *b.Settings
	}
	if g := b.Gateway; g != nil {
		in.Gateway = &ingress.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	return in
}

func createInput(b gen.CreateIngressInput) ingress.CreateInput {
	in := ingress.CreateInput{
		IngressGroupID:         entity.NewID[ingressgroupid.Kind](b.IngressGroupId),
		ExecutionEnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](b.ExecutionEnvironmentId),
		Kind:                   b.Kind,
	}
	if b.Settings != nil {
		in.Settings = *b.Settings
	}
	if g := b.Gateway; g != nil {
		in.Gateway = &ingress.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	return in
}

func response(v ingress.Ingress) gen.Ingress {
	out := gen.Ingress{
		Id:                     v.ID.UUID(),
		IngressGroupId:         v.IngressGroupID.UUID(),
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
		state := gen.IngressAuthState(a.State)
		out.AuthState = &state
		if a.Reason != "" {
			out.AuthFailureReason = &a.Reason
		}
	}
	return out
}
