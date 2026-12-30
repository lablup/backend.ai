package ingressgatewaygroupsrest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"

	"github.com/lablup/backend.ai/internal/api/ingressgatewaygroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgatewaygroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressgatewaygroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressgatewaygroupapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
		Middlewares:      []gen.MiddlewareFunc{rejectPurpose},
	})
}

// rejectPurpose answers 400 to an update body that names purpose. The decoder of the strict
// server drops a field its input does not have, so the update would pass as if the purpose had
// changed. GraphQL rejects it while the request is parsed, with the same code.
func rejectPurpose(next http.Handler) http.Handler {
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
				if strings.EqualFold(name, "purpose") {
					problem.RequestError(w, r, errors.New("the purpose of an ingress gateway group does not change"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// AdminCreateIngressGatewayGroup creates an ingress gateway group.
func (h *Handler) AdminCreateIngressGatewayGroup(ctx context.Context, req gen.AdminCreateIngressGatewayGroupRequestObject) (gen.AdminCreateIngressGatewayGroupResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateIngressGatewayGroup201JSONResponse(response(v)), nil
}

// GetIngressGatewayGroup reads one ingress gateway group.
func (h *Handler) GetIngressGatewayGroup(ctx context.Context, req gen.GetIngressGatewayGroupRequestObject) (gen.GetIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngressGatewayGroup200JSONResponse(response(v)), nil
}

// UpdateIngressGatewayGroup changes the fields sent.
func (h *Handler) UpdateIngressGatewayGroup(ctx context.Context, req gen.UpdateIngressGatewayGroupRequestObject) (gen.UpdateIngressGatewayGroupResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateIngressGatewayGroup200JSONResponse(response(v)), nil
}

// PurgeIngressGatewayGroup deletes an ingress gateway group.
func (h *Handler) PurgeIngressGatewayGroup(ctx context.Context, req gen.PurgeIngressGatewayGroupRequestObject) (gen.PurgeIngressGatewayGroupResponseObject, error) {
	v, err := h.ops.Purge(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngressGatewayGroup200JSONResponse(response(v)), nil
}

// updateInput converts an update body: a field left out stays, an empty list clears the list
// and a null wildcard domain clears the domain.
func updateInput(b gen.UpdateIngressGatewayGroupInput) (ingressgatewaygroup.UpdateInput, error) {
	in := ingressgatewaygroup.UpdateInput{
		Name:           b.Name,
		WildcardDomain: b.WildcardDomain,
		HTTPSPorts:     b.HttpsPorts,
		TCPPorts:       b.TcpPorts,
		IsDefault:      b.IsDefault,
	}
	if b.Network != nil {
		n := ingressgatewaygroup.Network(*b.Network)
		in.Network = &n
	}
	if b.AllowedClientIps != nil {
		ips, err := ingressgatewaygroupapi.ClientNetworks(errcode.Update, *b.AllowedClientIps)
		if err != nil {
			return ingressgatewaygroup.UpdateInput{}, err
		}
		in.AllowedClientIPs = &ips
	}
	return in, nil
}

func createInput(b gen.CreateIngressGatewayGroupInput) (ingressgatewaygroup.CreateInput, error) {
	in := ingressgatewaygroup.CreateInput{
		Name:           b.Name,
		Purpose:        ingressgatewaygroup.Purpose(b.Purpose),
		Network:        ingressgatewaygroup.Network(b.Network),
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
		if in.AllowedClientIPs, err = ingressgatewaygroupapi.ClientNetworks(errcode.Create, *b.AllowedClientIps); err != nil {
			return ingressgatewaygroup.CreateInput{}, err
		}
	}
	return in, nil
}

func response(v ingressgatewaygroup.IngressGatewayGroup) gen.IngressGatewayGroup {
	return gen.IngressGatewayGroup{
		Id:               v.ID.UUID(),
		Name:             v.Name,
		Purpose:          gen.IngressGatewayGroupPurpose(v.Purpose),
		Network:          gen.IngressGatewayGroupNetwork(v.Network),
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
