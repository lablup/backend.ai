package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressgroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressGroupTypeName is the GraphQL type name of an ingress group, the type name of its Relay id.
const ingressGroupTypeName = "IngressGroup"

// ingressGroupResolvers is the part of the Resolver the IngressGroup resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type ingressGroupResolvers struct {
	// IngressGroups runs the operations of the ingress group.
	IngressGroups ingressgroupapi.Ops
}

func (*ingressGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[ingressGroupTypeName] = dataloadgen.NewLoader(r.ingressGroupNodes, opts...)
}

// UseIngressGroups gives the resolver the Ops of the ingress groups.
func (r *Resolver) UseIngressGroups(ops ingressgroupapi.Ops) { r.IngressGroups = ops }

func ingressGroupID(id uuid.UUID) ingressgroupid.IngressGroupID {
	return entity.NewID[ingressgroupid.Kind](id)
}

func ingressGroupNode(v ingressgroup.IngressGroup) *gen.IngressGroup {
	out := &gen.IngressGroup{
		ID:               compat.EncodeID(ingressGroupTypeName, v.ID),
		EntityID:         v.ID.UUID(),
		Name:             v.Name,
		Purpose:          gen.IngressGroupPurpose(strings.ToUpper(string(v.Purpose))),
		Network:          gen.IngressGroupNetwork(strings.ToUpper(string(v.Network))),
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

func ingressGroupCreateInput(in gen.CreateIngressGroupInput) (ingressgroup.CreateInput, error) {
	out := ingressgroup.CreateInput{
		Name:           in.Name,
		Purpose:        ingressgroup.Purpose(strings.ToLower(string(in.Purpose))),
		Network:        ingressgroup.Network(strings.ToLower(string(in.Network))),
		WildcardDomain: in.WildcardDomain,
		Ports:          ingressgroup.PortPool{HTTPS: in.HTTPSPorts, TCP: in.TCPPorts},
		IsDefault:      in.IsDefault,
	}
	var err error
	out.AllowedClientIPs, err = ingressgroupapi.ClientNetworks(errcode.Create, in.AllowedClientIps)
	return out, err
}

// ingressGroupUpdateInput converts an update: a field left out stays, an empty list clears the
// list and a null wildcard domain clears the domain.
func ingressGroupUpdateInput(in gen.UpdateIngressGroupInput) (ingressgroup.UpdateInput, error) {
	out := ingressgroup.UpdateInput{
		Name:           in.Name,
		WildcardDomain: omittedPatch(in.WildcardDomain),
		IsDefault:      in.IsDefault,
	}
	if in.Network != nil {
		n := ingressgroup.Network(strings.ToLower(string(*in.Network)))
		out.Network = &n
	}
	if in.HTTPSPorts != nil {
		out.HTTPSPorts = &in.HTTPSPorts
	}
	if in.TCPPorts != nil {
		out.TCPPorts = &in.TCPPorts
	}
	if in.AllowedClientIps != nil {
		ips, err := ingressgroupapi.ClientNetworks(errcode.Update, in.AllowedClientIps)
		if err != nil {
			return ingressgroup.UpdateInput{}, err
		}
		out.AllowedClientIPs = &ips
	}
	return out, nil
}

// ingressGroupNodes is the batch function of the IngressGroup loader: it reads the ingress
// groups of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) ingressGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []ingressgroupid.IngressGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, ingressGroupID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.IngressGroups.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.IngressGroup, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = ingressGroupNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func domainIngressGroup(in gen.DomainIngressGroupPairInput) ingressgroup.DomainRelation {
	return ingressgroup.DomainRelation{HolderID: domainID(in.DomainID), IngressGroupID: ingressGroupID(in.IngressGroupID)}
}

func projectIngressGroup(in gen.ProjectIngressGroupPairInput) ingressgroup.ProjectRelation {
	return ingressgroup.ProjectRelation{HolderID: projectID(in.ProjectID), IngressGroupID: ingressGroupID(in.IngressGroupID)}
}

// allowedIngressGroups reads the ingress groups linked to a domain or a project.
func (r *Resolver) allowedIngressGroups(ctx context.Context, scope ingressgroup.Scope, filter *gen.IngressGroupFilter, orderBy []*gen.IngressGroupOrderBy, args pageinput.Args) (*gen.IngressGroupPage, error) {
	in, err := ingressGroupSearch(ctx, orderBy, args)
	if err != nil {
		return nil, err
	}
	in.Filter = ingressGroupFilter(filter)
	res, err := r.IngressGroups.SearchAllowed(ctx, scope, in)
	if err != nil {
		return nil, err
	}
	return ingressGroupPage(res), nil
}

// ingressGroupHolderSearch is the input of the search of the domains or the projects allowed to
// use an ingress group, without the filter.
func ingressGroupHolderSearch(ctx context.Context, args pageinput.Args) (ingressgroup.RelationSearchInput, error) {
	page, err := args.Page()
	return ingressgroup.RelationSearchInput{Page: page, Skip: pageSkip(ctx)}, err
}

func domainIngressGroupPage(res query.Result[ingressgroup.DomainRelation]) *gen.DomainIngressGroupPage {
	out := &gen.DomainIngressGroupPage{Items: make([]*gen.DomainIngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.DomainIngressGroup{DomainID: v.HolderID.UUID(), IngressGroupID: v.IngressGroupID.UUID()})
	}
	return out
}

func projectIngressGroupPage(res query.Result[ingressgroup.ProjectRelation]) *gen.ProjectIngressGroupPage {
	out := &gen.ProjectIngressGroupPage{Items: make([]*gen.ProjectIngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.ProjectIngressGroup{ProjectID: v.HolderID.UUID(), IngressGroupID: v.IngressGroupID.UUID()})
	}
	return out
}
