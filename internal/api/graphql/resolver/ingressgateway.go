package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressgatewayapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
)

// ingressGatewayTypeName is the GraphQL type name of an ingress gateway, the type name of its Relay id.
const ingressGatewayTypeName = "Ingress gateway"

// ingressGatewayResolvers is the part of the Resolver the Ingress gateway resolvers read: its Ops field and,
// in addNodeLoaders, its node loader.
type ingressGatewayResolvers struct {
	// Ingress gateways runs the operations of the ingress gateway.
	IngressGateways ingressgatewayapi.Ops
}

func (*ingressGatewayResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[ingressGatewayTypeName] = dataloadgen.NewLoader(r.ingressGatewayNodes, opts...)
}

// UseIngressGateways gives the resolver the Ops of the ingress gateways.
func (r *Resolver) UseIngressGateways(ops ingressgatewayapi.Ops) { r.IngressGateways = ops }

func ingressGatewayID(id uuid.UUID) ingressgatewayid.IngressGatewayID {
	return entity.NewID[ingressgatewayid.Kind](id)
}

func ingressGatewayNode(v ingressgateway.IngressGateway) *gen.IngressGateway {
	out := &gen.IngressGateway{
		ID:                     compat.EncodeID(ingressGatewayTypeName, v.ID),
		EntityID:               v.ID.UUID(),
		IngressGatewayGroupID:  v.IngressGatewayGroupID.UUID(),
		ExecutionEnvironmentID: v.ExecutionEnvironmentID.UUID(),
		Kind:                   string(v.Kind),
		Settings:               jsonValue(v.Settings.JSON()),
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
	}
	if g := v.Gateway; g != nil {
		out.Gateway = &gen.KubernetesGateway{Namespace: g.Namespace, Name: g.Name}
	}
	if a := v.Auth; a != nil {
		state := gen.IngressGatewayAuthState(strings.ToUpper(string(a.State)))
		out.AuthState = &state
		if a.Reason != "" {
			out.AuthFailureReason = &a.Reason
		}
	}
	return out
}

func ingressGatewayCreateInput(in gen.CreateIngressGatewayInput) (ingressgateway.CreateInput, error) {
	out := ingressgateway.CreateInput{
		IngressGatewayGroupID:  ingressGatewayGroupID(in.IngressGatewayGroupID),
		ExecutionEnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](in.ExecutionEnvironmentID),
		Kind:                   in.Kind,
	}
	if g := in.Gateway; g != nil {
		out.Gateway = &ingressgateway.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	if in.Settings != nil {
		raw, err := json.Marshal(in.Settings)
		if err != nil {
			return out, errcode.NewEntity(ingressgateway.Type(), errcode.Create, errcode.InvalidInput).WithMsg("settings is not JSON")
		}
		out.Settings = raw
	}
	return out, nil
}

// ingressGatewayUpdateInput converts an update: a field left out stays.
func ingressGatewayUpdateInput(in gen.UpdateIngressGatewayInput) (ingressgateway.UpdateInput, error) {
	out := ingressgateway.UpdateInput{Kind: in.Kind}
	if g := in.Gateway; g != nil {
		out.Gateway = &ingressgateway.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	if in.Settings != nil {
		raw, err := json.Marshal(in.Settings)
		if err != nil {
			return out, errcode.NewEntity(ingressgateway.Type(), errcode.Update, errcode.InvalidInput).WithMsg("settings is not JSON")
		}
		out.Settings = raw
	}
	return out, nil
}

// ingressGatewayNodes is the batch function of the Ingress gateway loader: it reads the ingress gateways of keys in
// one bulk get and answers one node per key, in the order of keys. One that is missing or
// unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) ingressGatewayNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []ingressgatewayid.IngressGatewayID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, ingressGatewayID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.IngressGateways.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.IngressGateway, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = ingressGatewayNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
