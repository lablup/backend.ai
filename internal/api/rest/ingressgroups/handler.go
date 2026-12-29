package ingressgroupsrest

import (
	"context"
	"net/http"
	"net/netip"

	"github.com/lablup/backend.ai/internal/api/ingressgroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressgroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressgroupapi.Ops, v *validate.Validator) {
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

// AdminCreateIngressGroup creates an ingress group.
func (h *Handler) AdminCreateIngressGroup(ctx context.Context, req gen.AdminCreateIngressGroupRequestObject) (gen.AdminCreateIngressGroupResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateIngressGroup201JSONResponse(response(v)), nil
}

// GetIngressGroup reads one ingress group.
func (h *Handler) GetIngressGroup(ctx context.Context, req gen.GetIngressGroupRequestObject) (gen.GetIngressGroupResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[ingressgroupid.Kind](req.IngressGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngressGroup200JSONResponse(response(v)), nil
}

func createInput(b gen.CreateIngressGroupInput) (ingressgroup.CreateInput, error) {
	in := ingressgroup.CreateInput{
		Name:           b.Name,
		Purpose:        ingressgroup.Purpose(b.Purpose),
		Network:        ingressgroup.Network(b.Network),
		WildcardDomain: b.WildcardDomain,
		IsDefault:      b.IsDefault != nil && *b.IsDefault,
	}
	if b.HttpsPorts != nil {
		in.Ports.HTTPS = *b.HttpsPorts
	}
	if b.TcpPorts != nil {
		in.Ports.TCP = *b.TcpPorts
	}
	if b.AllowedClientIps != nil {
		var err error
		if in.AllowedClientIPs, err = ingressgroupapi.ClientNetworks(*b.AllowedClientIps); err != nil {
			return ingressgroup.CreateInput{}, err
		}
	}
	return in, nil
}

func response(v ingressgroup.IngressGroup) gen.IngressGroup {
	return gen.IngressGroup{
		Id:               v.ID.UUID(),
		Name:             v.Name,
		Purpose:          gen.IngressGroupPurpose(v.Purpose),
		Network:          gen.IngressGroupNetwork(v.Network),
		WildcardDomain:   v.WildcardDomain,
		HttpsPorts:       append([]int{}, v.Ports.HTTPS...),
		TcpPorts:         append([]int{}, v.Ports.TCP...),
		AllowedClientIps: networkStrings(v.AllowedClientIPs),
		IsDefault:        v.IsDefault,
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
}

func networkStrings(prefixes []netip.Prefix) []string {
	out := make([]string, len(prefixes))
	for i, p := range prefixes {
		out[i] = p.String()
	}
	return out
}
