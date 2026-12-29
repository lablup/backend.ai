package ingressesrest

import (
	"context"
	"net/http"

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
		out.Gateway = &gen.IngressGateway{Namespace: g.Namespace, Name: g.Name}
	}
	return out
}
