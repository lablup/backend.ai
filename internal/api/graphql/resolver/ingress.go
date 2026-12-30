package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

// ingressTypeName is the GraphQL type name of an ingress, the type name of its Relay id.
const ingressTypeName = "Ingress"

// ingressResolvers is the part of the Resolver the Ingress resolvers read: its Ops field and,
// in addNodeLoaders, its node loader.
type ingressResolvers struct {
	// Ingresses runs the operations of the ingress.
	Ingresses ingressapi.Ops
}

func (*ingressResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[ingressTypeName] = dataloadgen.NewLoader(r.ingressNodes, opts...)
}

// UseIngresses gives the resolver the Ops of the ingresses.
func (r *Resolver) UseIngresses(ops ingressapi.Ops) { r.Ingresses = ops }

func ingressID(id uuid.UUID) ingressid.IngressID {
	return entity.NewID[ingressid.Kind](id)
}

func ingressNode(v ingress.Ingress) *gen.Ingress {
	out := &gen.Ingress{
		ID:                     compat.EncodeID(ingressTypeName, v.ID),
		EntityID:               v.ID.UUID(),
		IngressGroupID:         v.IngressGroupID.UUID(),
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
		state := gen.IngressAuthState(strings.ToUpper(string(a.State)))
		out.AuthState = &state
		if a.Reason != "" {
			out.AuthFailureReason = &a.Reason
		}
	}
	return out
}

func ingressCreateInput(in gen.CreateIngressInput) (ingress.CreateInput, error) {
	out := ingress.CreateInput{
		IngressGroupID:         ingressGroupID(in.IngressGroupID),
		ExecutionEnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](in.ExecutionEnvironmentID),
		Kind:                   in.Kind,
	}
	if g := in.Gateway; g != nil {
		out.Gateway = &ingress.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	if in.Settings != nil {
		raw, err := json.Marshal(in.Settings)
		if err != nil {
			return out, errcode.NewEntity(ingress.Type(), errcode.Create, errcode.InvalidInput).WithMsg("settings is not JSON")
		}
		out.Settings = raw
	}
	return out, nil
}

// ingressUpdateInput converts an update: a field left out stays.
func ingressUpdateInput(in gen.UpdateIngressInput) (ingress.UpdateInput, error) {
	out := ingress.UpdateInput{Kind: in.Kind}
	if g := in.Gateway; g != nil {
		out.Gateway = &ingress.Gateway{Namespace: g.Namespace, Name: g.Name}
	}
	if in.Settings != nil {
		raw, err := json.Marshal(in.Settings)
		if err != nil {
			return out, errcode.NewEntity(ingress.Type(), errcode.Update, errcode.InvalidInput).WithMsg("settings is not JSON")
		}
		out.Settings = raw
	}
	return out, nil
}

// ingressNodes is the batch function of the Ingress loader: it reads the ingresses of keys in
// one bulk get and answers one node per key, in the order of keys. One that is missing or
// unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) ingressNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []ingressid.IngressID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, ingressID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Ingresses.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Ingress, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = ingressNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
