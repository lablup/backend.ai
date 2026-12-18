package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/networkapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// networkResolvers is the part of the Resolver the Network resolvers read: its Ops and, in
// addNodeLoaders, its node loaders.
type networkResolvers struct {
	// Networks runs the operations of the network. UseNetworks sets it.
	Networks networkapi.Ops
}

// UseNetworks gives the resolver the network Ops. The network slot calls it in connect.
func (r *Resolver) UseNetworks(ops networkapi.Ops) { r.Networks = ops }

func (*networkResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[networkTypeName] = dataloadgen.NewLoader(r.networkNodes, opts...)
}

// networkTypeName is the GraphQL type name of a network, the type name of its Relay id.
const networkTypeName = "Network"

func networkID(id uuid.UUID) entity.NetworkID {
	return entity.NewID[entity.NetworkKind](id)
}

// networks returns the network Ops, or the error of a resolver the app did not wire.
func (r *Resolver) networks() (networkapi.Ops, error) {
	if r.Networks == nil {
		return nil, errcode.NewEntity(network.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the network Ops is not wired")
	}
	return r.Networks, nil
}

// allowedScope reads the allowed scope of an input.
func allowedScope(v *gen.NetworkAllowedScope) *network.AllowedScope {
	if v == nil {
		return nil
	}
	a := network.AllowedScope(strings.ToLower(string(*v)))
	return &a
}

func networkNode(n network.Network) *gen.Network {
	out := &gen.Network{
		ID: compat.EncodeID(networkTypeName, n.ID), EntityID: n.ID.UUID(), Name: n.Name, Driver: n.Driver, AllowedScope: gen.NetworkAllowedScope(strings.ToUpper(string(n.AllowedScope))),
		ProjectID: n.ProjectID.UUID(), State: gen.NetworkState(strings.ToUpper(string(n.State))),
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	}
	if n.DesiredState != network.NoRequest {
		d := gen.NetworkDesiredState(strings.ToUpper(string(n.DesiredState)))
		out.DesiredState = &d
	}
	return out
}

func networkPage(res query.Result[network.Network]) *gen.NetworkPage {
	out := &gen.NetworkPage{Items: make([]*gen.Network, 0, len(res.Items)), TotalCount: res.Total}
	for _, n := range res.Items {
		out.Items = append(out.Items, networkNode(n))
	}
	return out
}

func networkPayload(res query.Partial[entity.NetworkID, network.Network]) *gen.PartialBulkNetworkPayload {
	out := &gen.PartialBulkNetworkPayload{
		Successes: make([]*gen.Network, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, n := range res.Successes {
		out.Successes = append(out.Successes, networkNode(n))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

// networkNodes is the batch function of the Network node loader: one BulkGet for all the keys.
// A network that is missing or unreadable, and a key that is not of a row, is a nil node and no
// error.
func (r *Resolver) networkNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.NetworkID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, networkID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := r.networks()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Network, len(res.Successes))
	for _, n := range res.Successes {
		found[n.ID.UUID()] = networkNode(n)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func networkOrders(keys []*gen.NetworkOrderBy) []query.Order[network.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[network.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.Name != nil {
			out = append(out, query.Order[network.OrderField]{Field: network.OrderName, Direction: orderDirection(*k.Name)})
		}
		if k.CreatedAt != nil {
			out = append(out, query.Order[network.OrderField]{Field: network.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
		if k.UpdatedAt != nil {
			out = append(out, query.Order[network.OrderField]{Field: network.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func networkSearchInput(ctx context.Context, orderBy []*gen.NetworkOrderBy, limit, offset *int) (network.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return network.SearchInput{}, err
	}
	in := network.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = networkOrders(orderBy)
	}
	return in, nil
}

// networkFilterParts are the conditions the admin and the scoped filter share.
type networkFilterParts struct {
	entityID, projectID  *gen.UUIDFilter
	name, driver         *gen.StringFilter
	state                *gen.NetworkStateEnumFilter
	createdAt, updatedAt *gen.DateTimeFilter
	labels               *gen.EntityLabelRelationFilter
}

func networkFilterOf(p networkFilterParts) network.Filter {
	out := network.Filter{
		EntityID: uuidFilter(p.entityID), ProjectID: uuidFilter(p.projectID),
		Name: stringFilter(p.name), Driver: stringFilter(p.driver),
		CreatedAt: timeFilter(p.createdAt), UpdatedAt: timeFilter(p.updatedAt),
		Labels: entityLabelRelationFilter(p.labels),
	}
	if f := p.state; f != nil {
		out.State = enumFilter[gen.NetworkState, network.State](f.Equals, f.NotEquals, f.In, f.NotIn)
	}
	return out
}

func networkAdminFilter(f gen.AdminNetworkFilter) (network.Filter, error) {
	out := networkFilterOf(networkFilterParts{f.EntityID, f.ProjectID, f.Name, f.Driver, f.State, f.CreatedAt, f.UpdatedAt, f.Labels})
	nest := func(list []*gen.AdminNetworkFilter) ([]network.Filter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]network.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = networkAdminFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	var err error
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

func networkScopedFilter(f gen.ScopedNetworkFilter) (network.Filter, error) {
	out := networkFilterOf(networkFilterParts{f.EntityID, f.ProjectID, f.Name, f.Driver, f.State, f.CreatedAt, f.UpdatedAt, f.Labels})
	nest := func(list []*gen.ScopedNetworkFilter) ([]network.Filter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]network.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = networkScopedFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	var err error
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

func networkScopes(s gen.NetworkScope) ([]network.Scope, error) {
	ids := func(list []uuid.UUID, scope func(uuid.UUID) network.Scope) []entity.RuntimeID {
		out := make([]entity.RuntimeID, len(list))
		for i, id := range list {
			out[i] = scope(id).Runtime()
		}
		return out
	}
	return networkapi.Scopes(
		ids(s.DomainIds, func(id uuid.UUID) network.Scope { return network.DomainScope(entity.NewID[entity.DomainKind](id)) }),
		ids(s.ProjectIds, func(id uuid.UUID) network.Scope { return network.ProjectScope(entity.NewID[entity.ProjectKind](id)) }),
	)
}

func resourceGroupRef(id *uuid.UUID) *entity.ResourceGroupID {
	if id == nil {
		return nil
	}
	g := entity.NewID[entity.ResourceGroupKind](*id)
	return &g
}
