package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressgatewaygroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressGatewayGroupTypeName is the GraphQL type name of an ingress gateway group, the type name of its Relay id.
const ingressGatewayGroupTypeName = "IngressGatewayGroup"

// ingressGatewayGroupResolvers is the part of the Resolver the IngressGatewayGroup resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type ingressGatewayGroupResolvers struct {
	// IngressGatewayGroups runs the operations of the ingress gateway group.
	IngressGatewayGroups ingressgatewaygroupapi.Ops
}

func (*ingressGatewayGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[ingressGatewayGroupTypeName] = dataloadgen.NewLoader(r.ingressGatewayGroupNodes, opts...)
}

// UseIngressGatewayGroups gives the resolver the Ops of the ingress gateway groups.
func (r *Resolver) UseIngressGatewayGroups(ops ingressgatewaygroupapi.Ops) {
	r.IngressGatewayGroups = ops
}

func ingressGatewayGroupID(id uuid.UUID) ingressgatewaygroupid.IngressGatewayGroupID {
	return entity.NewID[ingressgatewaygroupid.Kind](id)
}

func ingressGatewayGroupNode(v ingressgatewaygroup.IngressGatewayGroup) *gen.IngressGatewayGroup {
	out := &gen.IngressGatewayGroup{
		ID:               compat.EncodeID(ingressGatewayGroupTypeName, v.ID),
		EntityID:         v.ID.UUID(),
		Name:             v.Name,
		Purpose:          gen.IngressGatewayGroupPurpose(strings.ToUpper(string(v.Purpose))),
		Network:          gen.IngressGatewayGroupNetwork(strings.ToUpper(string(v.Network))),
		WildcardDomain:   v.WildcardDomain,
		HTTPSPorts:       append([]int{}, v.Ports.HTTPS...),
		TCPPorts:         append([]int{}, v.Ports.TCP...),
		AllowedClientIps: make([]string, len(v.AllowedClientIPs)),
		IsDefault:        v.IsDefault,
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	for i, p := range v.AllowedClientIPs {
		out.AllowedClientIps[i] = p.String()
	}
	return out
}

func ingressGatewayGroupCreateInput(in gen.CreateIngressGatewayGroupInput) (ingressgatewaygroup.CreateInput, error) {
	out := ingressgatewaygroup.CreateInput{
		Name:           in.Name,
		Purpose:        ingressgatewaygroup.Purpose(strings.ToLower(string(in.Purpose))),
		Network:        ingressgatewaygroup.Network(strings.ToLower(string(in.Network))),
		WildcardDomain: in.WildcardDomain,
		Ports:          ingressgatewaygroup.PortPool{HTTPS: in.HTTPSPorts, TCP: in.TCPPorts},
		IsDefault:      in.IsDefault,
	}
	var err error
	out.AllowedClientIPs, err = ingressgatewaygroupapi.ClientNetworks(errcode.Create, in.AllowedClientIps)
	return out, err
}

// ingressGatewayGroupUpdateInput converts an update: a field left out stays, an empty list clears the
// list and a null wildcard domain clears the domain.
func ingressGatewayGroupUpdateInput(in gen.UpdateIngressGatewayGroupInput) (ingressgatewaygroup.UpdateInput, error) {
	out := ingressgatewaygroup.UpdateInput{
		Name:           in.Name,
		WildcardDomain: omittedPatch(in.WildcardDomain),
		IsDefault:      in.IsDefault,
	}
	if in.Network != nil {
		n := ingressgatewaygroup.Network(strings.ToLower(string(*in.Network)))
		out.Network = &n
	}
	if in.HTTPSPorts != nil {
		out.HTTPSPorts = &in.HTTPSPorts
	}
	if in.TCPPorts != nil {
		out.TCPPorts = &in.TCPPorts
	}
	if in.AllowedClientIps != nil {
		ips, err := ingressgatewaygroupapi.ClientNetworks(errcode.Update, in.AllowedClientIps)
		if err != nil {
			return ingressgatewaygroup.UpdateInput{}, err
		}
		out.AllowedClientIPs = &ips
	}
	return out, nil
}

// ingressGatewayGroupNodes is the batch function of the IngressGatewayGroup loader: it reads the ingress gateway
// groups of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) ingressGatewayGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []ingressgatewaygroupid.IngressGatewayGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, ingressGatewayGroupID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.IngressGatewayGroups.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.IngressGatewayGroup, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = ingressGatewayGroupNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func domainIngressGatewayGroup(in gen.DomainIngressGatewayGroupPairInput) ingressgatewaygroup.DomainRelation {
	return ingressgatewaygroup.DomainRelation{HolderID: domainID(in.DomainID), IngressGatewayGroupID: ingressGatewayGroupID(in.IngressGatewayGroupID)}
}

func projectIngressGatewayGroup(in gen.ProjectIngressGatewayGroupPairInput) ingressgatewaygroup.ProjectRelation {
	return ingressgatewaygroup.ProjectRelation{HolderID: projectID(in.ProjectID), IngressGatewayGroupID: ingressGatewayGroupID(in.IngressGatewayGroupID)}
}

// allowedIngressGatewayGroups reads the ingress gateway groups linked to a domain or a project.
func (r *Resolver) allowedIngressGatewayGroups(ctx context.Context, scope ingressgatewaygroup.Scope, filter *gen.IngressGatewayGroupFilter, orderBy []*gen.IngressGatewayGroupOrderBy, args pageinput.Args) (*gen.IngressGatewayGroupPage, error) {
	in, err := ingressGatewayGroupSearch(ctx, orderBy, args)
	if err != nil {
		return nil, err
	}
	in.Filter = ingressGatewayGroupFilter(filter)
	res, err := r.IngressGatewayGroups.SearchAllowed(ctx, scope, in)
	if err != nil {
		return nil, err
	}
	return ingressGatewayGroupPage(res), nil
}

// ingressGatewayGroupHolderSearch is the input of the search of the domains or the projects allowed to
// use an ingress gateway group, without the filter.
func ingressGatewayGroupHolderSearch(ctx context.Context, args pageinput.Args) (ingressgatewaygroup.RelationSearchInput, error) {
	page, err := args.Page()
	return ingressgatewaygroup.RelationSearchInput{Page: page, Skip: pageSkip(ctx)}, err
}

func domainIngressGatewayGroupPage(res query.Result[ingressgatewaygroup.DomainRelation]) *gen.DomainIngressGatewayGroupPage {
	out := &gen.DomainIngressGatewayGroupPage{Items: make([]*gen.DomainIngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.DomainIngressGatewayGroup{DomainID: v.HolderID.UUID(), IngressGatewayGroupID: v.IngressGatewayGroupID.UUID()})
	}
	return out
}

func projectIngressGatewayGroupPage(res query.Result[ingressgatewaygroup.ProjectRelation]) *gen.ProjectIngressGatewayGroupPage {
	out := &gen.ProjectIngressGatewayGroupPage{Items: make([]*gen.ProjectIngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.ProjectIngressGatewayGroup{ProjectID: v.HolderID.UUID(), IngressGatewayGroupID: v.IngressGatewayGroupID.UUID()})
	}
	return out
}
