package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/systemsessionenvironapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
)

// systemSessionEnvironResolvers is the part of the Resolver the SystemSessionEnviron resolvers
// read: its Ops and, in addNodeLoaders, its node loaders.
type systemSessionEnvironResolvers struct {
	// SystemSessionEnvirons runs the operations of the system session environ. UseSystemSessionEnvirons sets it.
	SystemSessionEnvirons systemsessionenvironapi.Ops
}

// UseSystemSessionEnvirons gives the resolver the Ops. The slot of the entity calls it in connect.
func (r *Resolver) UseSystemSessionEnvirons(ops systemsessionenvironapi.Ops) {
	r.SystemSessionEnvirons = ops
}

func (*systemSessionEnvironResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[systemSessionEnvironTypeName] = dataloadgen.NewLoader(r.systemSessionEnvironNodes, opts...)
}

// systemSessionEnvironTypeName is the GraphQL type name of a system session environ, the type name of its Relay id.
const systemSessionEnvironTypeName = "SystemSessionEnviron"

func systemSessionEnvironID(id uuid.UUID) entity.SystemSessionEnvironID {
	return entity.NewID[entity.SystemSessionEnvironKind](id)
}

func systemSessionEnvironIDs(list []uuid.UUID) []entity.SystemSessionEnvironID {
	out := make([]entity.SystemSessionEnvironID, len(list))
	for i, id := range list {
		out[i] = systemSessionEnvironID(id)
	}
	return out
}

// systemSessionEnvirons returns the Ops, or the error of a resolver the app did not wire.
func (r *Resolver) systemSessionEnvirons() (systemsessionenvironapi.Ops, error) {
	if r.SystemSessionEnvirons == nil {
		return nil, errcode.NewEntity(systemsessionenviron.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the system session environ Ops is not wired")
	}
	return r.SystemSessionEnvirons, nil
}

func systemSessionEnvironNode(v systemsessionenviron.SystemSessionEnviron) *gen.SystemSessionEnviron {
	return &gen.SystemSessionEnviron{
		ID: compat.EncodeID(systemSessionEnvironTypeName, v.ID), EntityID: v.ID.UUID(), Key: v.Key, ValueSource: string(v.ValueSource),
		ScopeType: gen.SystemSessionEnvironScopeType(strings.ToUpper(string(v.ScopeType))), ScopeID: v.ScopeID,
		State: gen.SystemSessionEnvironState(strings.ToUpper(string(v.State))), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, DeletedAt: v.DeletedAt,
	}
}

func systemSessionEnvironPage(res query.Result[systemsessionenviron.SystemSessionEnviron]) *gen.SystemSessionEnvironPage {
	out := &gen.SystemSessionEnvironPage{Items: make([]*gen.SystemSessionEnviron, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, systemSessionEnvironNode(v))
	}
	return out
}

func systemSessionEnvironPayload(res query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron]) *gen.PartialBulkSystemSessionEnvironPayload {
	out := &gen.PartialBulkSystemSessionEnvironPayload{
		Successes: make([]*gen.SystemSessionEnviron, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, systemSessionEnvironNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

// systemSessionEnvironNodes is the batch function of the SystemSessionEnviron node loader: one
// BulkGet for all the keys. A node that is missing or unreadable is nil and no error.
func (r *Resolver) systemSessionEnvironNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.SystemSessionEnvironID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, systemSessionEnvironID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := r.systemSessionEnvirons()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.SystemSessionEnviron, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = systemSessionEnvironNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func systemSessionEnvironOrders(keys []*gen.SystemSessionEnvironOrderBy) []query.Order[systemsessionenviron.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[systemsessionenviron.OrderField], 0, len(keys))
	add := func(d *gen.OrderDirection, f systemsessionenviron.OrderField) {
		if d != nil {
			out = append(out, query.Order[systemsessionenviron.OrderField]{Field: f, Direction: orderDirection(*d)})
		}
	}
	for _, k := range keys {
		add(k.Key, systemsessionenviron.OrderKey)
		add(k.ValueSource, systemsessionenviron.OrderValueSource)
		add(k.CreatedAt, systemsessionenviron.OrderCreatedAt)
		add(k.UpdatedAt, systemsessionenviron.OrderUpdatedAt)
	}
	return out
}

func systemSessionEnvironSearchInput(ctx context.Context, orderBy []*gen.SystemSessionEnvironOrderBy, limit, offset *int) (systemsessionenviron.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return systemsessionenviron.SearchInput{}, err
	}
	in := systemsessionenviron.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = systemSessionEnvironOrders(orderBy)
	}
	return in, nil
}

// systemSessionEnvironFilterParts are the conditions the admin, the scoped and the public filter share.
type systemSessionEnvironFilterParts struct {
	entityID, scopeID               *gen.UUIDFilter
	key, valueSource                *gen.StringFilter
	scopeType                       *gen.SystemSessionEnvironScopeTypeEnumFilter
	state                           *gen.SystemSessionEnvironStateEnumFilter
	createdAt, updatedAt, deletedAt *gen.DateTimeFilter
	labels                          *gen.EntityLabelRelationFilter
}

func systemSessionEnvironFilterOf(p systemSessionEnvironFilterParts) systemsessionenviron.Filter {
	out := systemsessionenviron.Filter{
		EntityID: uuidFilter(p.entityID), ScopeID: uuidFilter(p.scopeID),
		CreatedAt: timeFilter(p.createdAt), UpdatedAt: timeFilter(p.updatedAt), DeletedAt: timeFilter(p.deletedAt),
		Labels: entityLabelRelationFilter(p.labels),
	}
	if p.key != nil {
		out.Key = stringFilter(p.key)
	}
	if p.valueSource != nil {
		out.ValueSource = stringFilter(p.valueSource)
	}
	if f := p.scopeType; f != nil {
		out.ScopeType = enumFilter[gen.SystemSessionEnvironScopeType, systemsessionenviron.ScopeType](f.Equals, f.NotEquals, f.In, f.NotIn)
	}
	if f := p.state; f != nil {
		out.State = enumFilter[gen.SystemSessionEnvironState, lifecycle.State](f.Equals, f.NotEquals, f.In, f.NotIn)
	}
	return out
}

func systemSessionEnvironPublicFilter(f gen.SystemSessionEnvironFilter) systemsessionenviron.Filter {
	return systemSessionEnvironFilterOf(systemSessionEnvironFilterParts{f.EntityID, f.ScopeID, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, nil})
}

func systemSessionEnvironAdminFilter(f gen.AdminSystemSessionEnvironFilter) systemsessionenviron.Filter {
	out := systemSessionEnvironFilterOf(systemSessionEnvironFilterParts{f.EntityID, f.ScopeID, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels})
	nest := func(list []*gen.AdminSystemSessionEnvironFilter) []systemsessionenviron.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]systemsessionenviron.Filter, len(list))
		for i, c := range list {
			res[i] = systemSessionEnvironAdminFilter(*c)
		}
		return res
	}
	out.And, out.Or, out.Not = nest(f.And), nest(f.Or), nest(f.Not)
	return out
}

func systemSessionEnvironScopedFilter(f gen.ScopedSystemSessionEnvironFilter) systemsessionenviron.Filter {
	out := systemSessionEnvironFilterOf(systemSessionEnvironFilterParts{f.EntityID, f.ScopeID, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels})
	nest := func(list []*gen.ScopedSystemSessionEnvironFilter) []systemsessionenviron.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]systemsessionenviron.Filter, len(list))
		for i, c := range list {
			res[i] = systemSessionEnvironScopedFilter(*c)
		}
		return res
	}
	out.And, out.Or, out.Not = nest(f.And), nest(f.Or), nest(f.Not)
	return out
}
