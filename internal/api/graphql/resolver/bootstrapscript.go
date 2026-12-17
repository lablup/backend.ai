package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/bootstrapscriptapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// bootstrapScriptResolvers is the part of the Resolver the BootstrapScript resolvers read: its Ops and, in
// addNodeLoaders, its node loaders.
type bootstrapScriptResolvers struct {
	// BootstrapScripts runs the operations of the bootstrap script. UseBootstrapScripts sets it.
	BootstrapScripts bootstrapscriptapi.Ops
}

// UseBootstrapScripts gives the resolver the bootstrap script Ops. The slot calls it in connect.
func (r *Resolver) UseBootstrapScripts(ops bootstrapscriptapi.Ops) { r.BootstrapScripts = ops }

func (*bootstrapScriptResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[bootstrapScriptTypeName] = dataloadgen.NewLoader(r.bootstrapScriptNodes, opts...)
	nodes[bootstrapScriptRevisionTypeName] = dataloadgen.NewLoader(r.bootstrapScriptRevisionNodes, opts...)
}

// bootstrapScriptTypeName is the GraphQL type name of a bootstrap script, the type name of its Relay id.
const bootstrapScriptTypeName = "BootstrapScript"

// bootstrapScriptRevisionTypeName is the GraphQL type name of a revision, the type name of its Relay id.
const bootstrapScriptRevisionTypeName = "BootstrapScriptRevision"

func bootstrapScriptID(id uuid.UUID) entity.BootstrapScriptID {
	return entity.NewFieldID[entity.BootstrapScriptKind](id)
}

// bootstrapScripts returns the bootstrap script Ops, or the error of a resolver the app did not wire.
func (r *Resolver) bootstrapScripts() (bootstrapscriptapi.Ops, error) {
	if r.BootstrapScripts == nil {
		return nil, errcode.NewEntity(bootstrapscript.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the bootstrap script Ops is not wired")
	}
	return r.BootstrapScripts, nil
}

func bootstrapScriptNode(s bootstrapscript.Script) *gen.BootstrapScript {
	return &gen.BootstrapScript{
		ID: compat.EncodeRelayID(bootstrapScriptTypeName, s.ID.UUID()), FieldID: s.ID.UUID(), UserID: s.UserID.UUID(),
		IsDefault: s.IsDefault, CreatedAt: s.CreatedAt,
	}
}

func bootstrapScriptRevisionNode(v bootstrapscript.Revision) *gen.BootstrapScriptRevision {
	out := &gen.BootstrapScriptRevision{
		ID: compat.EncodeRelayID(bootstrapScriptRevisionTypeName, v.ID.UUID()), FieldID: v.ID.UUID(),
		BootstrapScriptID: v.ScriptID.UUID(), RevisionNumber: int(v.RevisionNumber), Script: v.Script, CreatedAt: v.CreatedAt,
	}
	if v.CreatorID != nil {
		id := v.CreatorID.UUID()
		out.CreatorID = &id
	}
	return out
}

func bootstrapScriptPage(res query.Result[bootstrapscript.Script]) *gen.BootstrapScriptPage {
	out := &gen.BootstrapScriptPage{Items: make([]*gen.BootstrapScript, 0, len(res.Items)), TotalCount: res.Total}
	for _, s := range res.Items {
		out.Items = append(out.Items, bootstrapScriptNode(s))
	}
	return out
}

// bootstrapScriptNodes is the batch function of the BootstrapScript node loader: one BulkGet
// for all the keys. A script that is missing or unreadable, and a key that is not of a row, is
// a nil node and no error.
func (r *Resolver) bootstrapScriptNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.BootstrapScriptID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, bootstrapScriptID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := r.bootstrapScripts()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.BootstrapScript, len(res.Successes))
	for _, s := range res.Successes {
		found[s.ID.UUID()] = bootstrapScriptNode(s)
	}
	for i, k := range keys {
		if s, ok := found[k.First]; ok && k.isRow() {
			out[i] = s
		}
	}
	return out, nil
}

// bootstrapScriptRevisionNodes is the batch function of the BootstrapScriptRevision node loader:
// one BulkGetRevisions for all the keys. A revision that is missing or unreadable, and a key that
// is not of a row, is a nil node and no error.
func (r *Resolver) bootstrapScriptRevisionNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.BootstrapScriptRevisionID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewFieldID[entity.BootstrapScriptRevisionKind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := r.bootstrapScripts()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGetRevisions(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.BootstrapScriptRevision, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = bootstrapScriptRevisionNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func bootstrapScriptSearchInput(ctx context.Context, orderBy []*gen.BootstrapScriptOrderBy, limit, offset *int) (bootstrapscript.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return bootstrapscript.SearchInput{}, err
	}
	in := bootstrapscript.SearchInput{Page: page, Skip: pageSkip(ctx)}
	for _, k := range orderBy {
		if k.CreatedAt != nil {
			in.Order = append(in.Order, query.Order[bootstrapscript.OrderField]{Field: bootstrapscript.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return in, nil
}

func bootstrapScriptFilterOf(fieldID *gen.UUIDFilter, isDefault *bool, createdAt *gen.DateTimeFilter) bootstrapscript.Filter {
	return bootstrapscript.Filter{FieldID: uuidFilter(fieldID), IsDefault: isDefault, CreatedAt: timeFilter(createdAt)}
}

func bootstrapScriptScopedFilter(f gen.ScopedBootstrapScriptFilter) bootstrapscript.Filter {
	out := bootstrapScriptFilterOf(f.FieldID, f.IsDefault, f.CreatedAt)
	nest := func(list []*gen.ScopedBootstrapScriptFilter) []bootstrapscript.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]bootstrapscript.Filter, len(list))
		for i, c := range list {
			res[i] = bootstrapScriptScopedFilter(*c)
		}
		return res
	}
	out.And, out.Or, out.Not = nest(f.And), nest(f.Or), nest(f.Not)
	return out
}

func bootstrapScriptRevisionInput(ctx context.Context, f *gen.BootstrapScriptRevisionFilter, orderBy []*gen.BootstrapScriptRevisionOrderBy, limit, offset *int) (bootstrapscript.RevisionSearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return bootstrapscript.RevisionSearchInput{}, err
	}
	in := bootstrapscript.RevisionSearchInput{Page: page, Skip: pageSkip(ctx)}
	if f != nil {
		in.Filter = bootstrapscript.RevisionFilter{RevisionNumber: intFilter(f.RevisionNumber), CreatedAt: timeFilter(f.CreatedAt)}
	}
	for _, k := range orderBy {
		if k.RevisionNumber != nil {
			in.Order = append(in.Order, query.Order[bootstrapscript.RevisionOrderField]{Field: bootstrapscript.OrderRevisionNumber, Direction: orderDirection(*k.RevisionNumber)})
		}
		if k.CreatedAt != nil {
			in.Order = append(in.Order, query.Order[bootstrapscript.RevisionOrderField]{Field: bootstrapscript.OrderRevisionCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return in, nil
}

// bootstrapScriptsOf searches the scripts of users, for the scoped, the my and the User field.
func (r *Resolver) bootstrapScriptsOf(ctx context.Context, users []entity.UserID, filter bootstrapscript.Filter, orderBy []*gen.BootstrapScriptOrderBy, limit, offset *int) (*gen.BootstrapScriptPage, error) {
	ops, err := r.bootstrapScripts()
	if err != nil {
		return nil, err
	}
	in, err := bootstrapScriptSearchInput(ctx, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	in.Filter = filter
	res, err := ops.ScopedSearch(ctx, users, in)
	if err != nil {
		return nil, err
	}
	return bootstrapScriptPage(res), nil
}
