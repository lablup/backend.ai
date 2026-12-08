package resolver

import (
	"context"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxNodes is the number of ids `nodes` takes at most (BEP-1086).
const MaxNodes = 100

// defaultNodeWait is the wait of a node loader when Options.NodeWait is zero.
const defaultNodeWait = 2 * time.Millisecond

// Options are the settings of the resolver.
type Options struct {
	// NodeWait is how long a node loader waits for more ids before it reads. Zero means 2ms.
	NodeWait time.Duration
}

// nodeKey is the id of a node a loader reads: the uuid of a row in First, or the two ends of a
// relation in First and Second.
type nodeKey struct {
	First, Second uuid.UUID
}

func (k nodeKey) isRow() bool { return k.Second == uuid.Nil }

func keyOf(id compat.NodeID) nodeKey {
	if len(id.UUIDs) == 2 {
		return nodeKey{First: id.UUIDs[0], Second: id.UUIDs[1]}
	}
	return nodeKey{First: id.UUIDs[0]}
}

// nodeLoader reads the nodes of one GraphQL type. It batches the ids asked within a wait, of
// every `node` and `nodes` field of the request, into one read that answers one node per id:
// nil for a node that is missing, unreadable or whose id has not the form of the type.
type nodeLoader = dataloadgen.Loader[nodeKey, gen.Node]

type loadersKey struct{}

// nodeLoaders returns one loader per GraphQL type name that has a node. This is the one place
// that maps a type to its loader: a new entity adds one entry. A type not listed resolves to
// null. A loader caches what it read, so it lives as long as one request.
func (r *Resolver) nodeLoaders() map[string]*nodeLoader {
	wait := r.Options.NodeWait
	if wait <= 0 {
		wait = defaultNodeWait
	}
	opts := []dataloadgen.Option{dataloadgen.WithWait(wait), dataloadgen.WithBatchCapacity(domain.MaxBulkItems)}
	return map[string]*nodeLoader{
		domainTypeName:         dataloadgen.NewLoader(r.domainNodes, opts...),
		domainRegistryTypeName: dataloadgen.NewLoader(r.domainRegistryNodes, opts...),
	}
}

// operationLoaders is the extension that puts the loaders of a request in its context.
type operationLoaders struct{ r *Resolver }

func (operationLoaders) ExtensionName() string { return "NodeLoaders" }

func (operationLoaders) Validate(graphql.ExecutableSchema) error { return nil }

func (e operationLoaders) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	return next(context.WithValue(ctx, loadersKey{}, e.r.nodeLoaders()))
}

// loadersOf returns the loaders of the request. A context that has none (the resolver used
// without NewHandler) gets loaders of its own, so only the batching across fields is lost.
func (r *Resolver) loadersOf(ctx context.Context) map[string]*nodeLoader {
	if l, ok := ctx.Value(loadersKey{}).(map[string]*nodeLoader); ok {
		return l
	}
	return r.nodeLoaders()
}

// resolveNodes returns one node per id in the order of ids, through the loaders of the
// request. An id that does not decode, or more than MaxNodes ids, is an InvalidInput error; an
// id of a type with no loader, and a node that is missing or unreadable, is nil.
func (r *Resolver) resolveNodes(ctx context.Context, ids []string) ([]gen.Node, error) {
	if len(ids) > MaxNodes {
		return nil, errcode.NewSystem(relayDomain, errcode.Read, errcode.InvalidInput).WithMsg("nodes takes at most 100 ids")
	}
	loaders := r.loadersOf(ctx)
	thunks := make([]func() (gen.Node, error), len(ids))
	for i, id := range ids {
		v, err := DecodeNodeID(id)
		if err != nil {
			return nil, err
		}
		if l, ok := loaders[v.TypeName]; ok {
			thunks[i] = l.LoadThunk(ctx, keyOf(v))
		}
	}
	out := make([]gen.Node, len(ids))
	for i, thunk := range thunks {
		if thunk == nil {
			continue
		}
		n, err := thunk()
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}
