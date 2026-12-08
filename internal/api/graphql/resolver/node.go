package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxNodes is the number of ids `nodes` takes at most (BEP-1086).
const MaxNodes = 100

// nodeLoader reads the nodes of one GraphQL type: it takes the decoded ids of that type and
// answers one node per id in the same order, nil for a node that is missing, unreadable or
// whose id has not the form of the type.
type nodeLoader func(ctx context.Context, ids []compat.NodeID) ([]gen.Node, error)

// nodeLoaders maps the GraphQL type name of an id to its loader. A type that `node` resolves
// is one entry here; a type not listed resolves to null.
func (r *Resolver) nodeLoaders() map[string]nodeLoader {
	return map[string]nodeLoader{
		domainTypeName:         r.domainNodes,
		domainRegistryTypeName: r.domainRegistryNodes,
	}
}

// resolveNodes returns one node per id in the order of ids. An id that does not decode, or
// more than MaxNodes ids, is an InvalidInput error; an id of a type with no loader, and a
// node that is missing or unreadable, is nil. The ids of one type are read together.
func (r *Resolver) resolveNodes(ctx context.Context, ids []string) ([]gen.Node, error) {
	if len(ids) > MaxNodes {
		return nil, errcode.NewSystem(relayDomain, errcode.Read, errcode.InvalidInput).WithMsg("nodes takes at most 100 ids")
	}
	type group struct {
		at  []int
		ids []compat.NodeID
	}
	groups := map[string]*group{}
	for i, id := range ids {
		v, err := DecodeNodeID(id)
		if err != nil {
			return nil, err
		}
		g := groups[v.TypeName]
		if g == nil {
			g = &group{}
			groups[v.TypeName] = g
		}
		g.at, g.ids = append(g.at, i), append(g.ids, v)
	}
	out := make([]gen.Node, len(ids))
	loaders := r.nodeLoaders()
	for typeName, g := range groups {
		load, ok := loaders[typeName]
		if !ok {
			continue
		}
		nodes, err := load(ctx, g.ids)
		if err != nil {
			return nil, err
		}
		for j, n := range nodes {
			out[g.at[j]] = n
		}
	}
	return out, nil
}
