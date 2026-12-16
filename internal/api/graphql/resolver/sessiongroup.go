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
	"github.com/lablup/backend.ai/internal/api/sessiongroupapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

// sessionGroupResolvers is the part of the Resolver the SessionGroup resolvers read: its Ops and, in
// addNodeLoaders, its node loaders.
type sessionGroupResolvers struct {
	// SessionGroups runs the operations of the session group. UseSessionGroups sets it.
	SessionGroups sessiongroupapi.Ops
}

// UseSessionGroups gives the resolver the session group Ops. The session group slot calls it in connect.
func (r *Resolver) UseSessionGroups(ops sessiongroupapi.Ops) { r.SessionGroups = ops }

func (*sessionGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[sessionGroupTypeName] = dataloadgen.NewLoader(r.sessionGroupNodes, opts...)
}

// sessionGroupTypeName is the GraphQL type name of a session group, the type name of its Relay id.
const sessionGroupTypeName = "SessionGroup"

func sessionGroupID(id uuid.UUID) entity.SessionGroupID {
	return entity.NewID[entity.SessionGroupKind](id)
}

// sessionGroups returns the session group Ops, or the error of a resolver the app did not wire.
func (r *Resolver) sessionGroups() (sessiongroupapi.Ops, error) {
	if r.SessionGroups == nil {
		return nil, errcode.NewEntity(sessiongroup.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the session group Ops is not wired")
	}
	return r.SessionGroups, nil
}

func sessionGroupNode(g sessiongroup.SessionGroup) *gen.SessionGroup {
	return &gen.SessionGroup{
		ID: compat.EncodeID(sessionGroupTypeName, g.ID), EntityID: g.ID.UUID(), ProjectID: g.ProjectID.UUID(),
		OwnerUserID:          g.OwnerUserID.UUID(),
		PlacementDirection:   gen.SessionGroupPlacementDirection(strings.ToUpper(string(g.Direction))),
		PlacementEnforcement: gen.SessionGroupPlacementEnforcement(strings.ToUpper(string(g.Enforcement))),
		CreatedAt:            g.CreatedAt, UpdatedAt: g.UpdatedAt, DeletedAt: g.DeletedAt,
	}
}

func sessionGroupPage(res query.Result[sessiongroup.SessionGroup]) *gen.SessionGroupPage {
	out := &gen.SessionGroupPage{Items: make([]*gen.SessionGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, sessionGroupNode(g))
	}
	return out
}

func sessionGroupPayload(res query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup]) *gen.PartialBulkSessionGroupPayload {
	out := &gen.PartialBulkSessionGroupPayload{
		Successes: make([]*gen.SessionGroup, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, g := range res.Successes {
		out.Successes = append(out.Successes, sessionGroupNode(g))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

// sessionGroupNodes is the batch function of the SessionGroup node loader: one BulkGet for all the keys.
// A group that is missing or unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) sessionGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.SessionGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, sessionGroupID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := r.sessionGroups()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.SessionGroup, len(res.Successes))
	for _, g := range res.Successes {
		found[g.ID.UUID()] = sessionGroupNode(g)
	}
	for i, k := range keys {
		if g, ok := found[k.First]; ok && k.isRow() {
			out[i] = g
		}
	}
	return out, nil
}

func sessionGroupOrders(keys []*gen.SessionGroupOrderBy) []query.Order[sessiongroup.OrderField] {
	out := make([]query.Order[sessiongroup.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[sessiongroup.OrderField]{Field: sessiongroup.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
		if k.UpdatedAt != nil {
			out = append(out, query.Order[sessiongroup.OrderField]{Field: sessiongroup.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func sessionGroupSearchInput(ctx context.Context, orderBy []*gen.SessionGroupOrderBy, limit, offset *int) (sessiongroup.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return sessiongroup.SearchInput{}, err
	}
	in := sessiongroup.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = sessionGroupOrders(orderBy)
	}
	return in, nil
}

// sessionGroupFilterParts are the conditions the admin, the scoped and the plain filter share.
type sessionGroupFilterParts struct {
	entityID, projectID, ownerUserID *gen.UUIDFilter
	direction                        *gen.SessionGroupPlacementDirectionEnumFilter
	enforcement                      *gen.SessionGroupPlacementEnforcementEnumFilter
	createdAt, updatedAt, deletedAt  *gen.DateTimeFilter
	labels                           *gen.EntityLabelRelationFilter
	sessions                         *gen.SessionRelationFilter
}

func sessionGroupFilterOf(p sessionGroupFilterParts) (sessiongroup.Filter, error) {
	if p.sessions != nil {
		return sessiongroup.Filter{}, sessiongroupapi.InvalidFilter(sessiongroupapi.UnsupportedSessionsFilter)
	}
	out := sessiongroup.Filter{
		EntityID: uuidFilter(p.entityID), ProjectID: uuidFilter(p.projectID), OwnerUserID: uuidFilter(p.ownerUserID),
		CreatedAt: timeFilter(p.createdAt), UpdatedAt: timeFilter(p.updatedAt), DeletedAt: timeFilter(p.deletedAt),
		Labels: entityLabelRelationFilter(p.labels),
	}
	if f := p.direction; f != nil {
		out.Direction = enumFilter[gen.SessionGroupPlacementDirection, sessiongroup.Direction](f.Equals, f.NotEquals, f.In, f.NotIn)
	}
	if f := p.enforcement; f != nil {
		out.Enforcement = enumFilter[gen.SessionGroupPlacementEnforcement, sessiongroup.Enforcement](f.Equals, f.NotEquals, f.In, f.NotIn)
	}
	return out, nil
}

func sessionGroupAdminFilter(f gen.AdminSessionGroupFilter) (sessiongroup.Filter, error) {
	out, err := sessionGroupFilterOf(sessionGroupFilterParts{f.EntityID, f.ProjectID, f.OwnerUserID, f.PlacementDirection, f.PlacementEnforcement, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels, f.Sessions})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.AdminSessionGroupFilter) ([]sessiongroup.Filter, error) {
		res := make([]sessiongroup.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = sessionGroupAdminFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

func sessionGroupScopedFilter(f gen.ScopedSessionGroupFilter) (sessiongroup.Filter, error) {
	out, err := sessionGroupFilterOf(sessionGroupFilterParts{f.EntityID, f.ProjectID, f.OwnerUserID, f.PlacementDirection, f.PlacementEnforcement, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels, f.Sessions})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.ScopedSessionGroupFilter) ([]sessiongroup.Filter, error) {
		res := make([]sessiongroup.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = sessionGroupScopedFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

func sessionGroupScopes(s gen.SessionGroupScope) ([]sessiongroup.Scope, error) {
	ids := func(list []uuid.UUID, scope func(uuid.UUID) sessiongroup.Scope) []entity.RuntimeID {
		out := make([]entity.RuntimeID, len(list))
		for i, id := range list {
			out[i] = scope(id).Runtime()
		}
		return out
	}
	return sessiongroupapi.Scopes(
		ids(s.DomainIds, func(id uuid.UUID) sessiongroup.Scope {
			return sessiongroup.DomainScope(entity.NewID[entity.DomainKind](id))
		}),
		ids(s.ProjectIds, func(id uuid.UUID) sessiongroup.Scope {
			return sessiongroup.ProjectScope(entity.NewID[entity.ProjectKind](id))
		}),
		ids(s.UserIds, func(id uuid.UUID) sessiongroup.Scope {
			return sessiongroup.UserScope(entity.NewID[entity.UserKind](id))
		}),
	)
}

func sessionGroupUpdateInput(in gen.UpdateSessionGroupInput) sessiongroup.UpdateInput {
	var out sessiongroup.UpdateInput
	if in.PlacementDirection != nil {
		d := sessiongroup.Direction(strings.ToLower(string(*in.PlacementDirection)))
		out.Direction = &d
	}
	if in.PlacementEnforcement != nil {
		e := sessiongroup.Enforcement(strings.ToLower(string(*in.PlacementEnforcement)))
		out.Enforcement = &e
	}
	return out
}

// loadNode reads the node of the type typeName with the id id through the loader of the
// request. A node that is missing or unreadable is nil.
func (r *Resolver) loadNode(ctx context.Context, typeName string, id uuid.UUID) (gen.Node, error) {
	l, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return nil, nil
	}
	return l.Load(ctx, nodeKey{First: id})
}

// sessionGroupOf reads the group a node names, for a field the node does not carry.
func (r *Resolver) sessionGroupOf(ctx context.Context, obj *gen.SessionGroup) (sessiongroup.SessionGroup, error) {
	ops, err := r.sessionGroups()
	if err != nil {
		return sessiongroup.SessionGroup{}, err
	}
	return ops.Get(ctx, sessionGroupID(obj.EntityID))
}

// sessionFilterScoped is the conditions of a SessionFilter as a ScopedSessionFilter.
func sessionFilterScoped(f gen.SessionFilter) gen.ScopedSessionFilter {
	return gen.ScopedSessionFilter{
		EntityID: f.EntityID, Name: f.Name, SessionType: f.SessionType, Tier: f.Tier, Priority: f.Priority,
		IsPreemptible: f.IsPreemptible, ClusterSize: f.ClusterSize, Tag: f.Tag, State: f.State,
		DesiredState: f.DesiredState, Result: f.Result, NetworkType: f.NetworkType, NetworkID: f.NetworkID,
		ProjectID: f.ProjectID, UserID: f.UserID, ResourceGroupID: f.ResourceGroupID, SessionGroupID: f.SessionGroupID,
		ReplicaID: f.ReplicaID, BatchTimeoutSec: f.BatchTimeoutSec, RequestedStartsAt: f.RequestedStartsAt,
		StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}
