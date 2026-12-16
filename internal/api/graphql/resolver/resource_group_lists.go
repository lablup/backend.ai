package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// relationArgs are the arguments of a relation list field under a resource group and what the
// request selects from its page.
type relationArgs[K resourcegroup.ScopeKind] struct {
	Filter resourcegroup.RelationFilter[K]
	Page   query.Page
	Skip   query.Skip
}

// volumeArgs are the arguments of `ResourceGroup.storageVolumes`.
type volumeArgs struct {
	Filter resourcegroup.StorageVolumeFilter
	Page   query.Page
	Skip   query.Skip
}

// resourceGroupLoaders batch the fields of the resource group of one request: the lists of its
// relations (`domains`, `projects`, `users`, `storageVolumes`) and the `resourceGroup` field of
// the assignment types, which reads through the node loader of the resource group.
type resourceGroupLoaders struct {
	domains  *listLoader[uuid.UUID, relationArgs[entity.DomainKind], *gen.DomainResourceGroupPage]
	projects *listLoader[uuid.UUID, relationArgs[entity.ProjectKind], *gen.ProjectResourceGroupPage]
	users    *listLoader[uuid.UUID, relationArgs[entity.UserKind], *gen.UserResourceGroupPage]
	volumes  *listLoader[uuid.UUID, volumeArgs, *gen.ResourceGroupStorageVolumePage]
	nodes    *nodeLoader
}

func newResourceGroupLoaders(r *Resolver, nodes *nodeLoader, opts ...dataloadgen.Option) *resourceGroupLoaders {
	return &resourceGroupLoaders{
		domains:  newListLoader(relationListRead(r.ResourceGroupDomains, domainResourceGroupPage), opts...),
		projects: newListLoader(relationListRead(r.ResourceGroupProjects, projectResourceGroupPage), opts...),
		users:    newListLoader(relationListRead(r.ResourceGroupUsers, userResourceGroupPage), opts...),
		volumes:  newListLoader(r.resourceGroupStorageVolumeListRead, opts...),
		nodes:    nodes,
	}
}

// relationListRead reads the page of the relations of each resource group of parents, with one
// list.
func relationListRead[K resourcegroup.ScopeKind, Pg any](ops resourcegroupapi.RelationOps[K], toPage func(query.Result[resourcegroup.Relation[K]]) Pg) listRead[uuid.UUID, relationArgs[K], Pg] {
	return func(ctx context.Context, parents []uuid.UUID, args relationArgs[K]) (listPages[uuid.UUID, Pg], error) {
		in := resourcegroup.RelationListInput[K]{Filter: args.Filter, Page: args.Page, Skip: args.Skip}
		for _, p := range parents {
			in.ResourceGroups = append(in.ResourceGroups, resourceGroupID(p))
		}
		res, err := ops.List(ctx, in)
		if err != nil {
			return listPages[uuid.UUID, Pg]{}, err
		}
		pages := make(map[uuid.UUID]Pg, len(res.Successes))
		for _, list := range res.Successes {
			pages[list.ResourceGroupID.UUID()] = toPage(list.Page)
		}
		failed := make(map[uuid.UUID]error, len(res.Failed))
		for _, f := range res.Failed {
			failed[f.ID.UUID()] = f.Err
		}
		return listPages[uuid.UUID, Pg]{Pages: pages, Failed: failed}, nil
	}
}

// loadRelationPage returns the page of the relations under the resource group, through the
// loader of the request.
func loadRelationPage[K resourcegroup.ScopeKind, F, Pg any](ctx context.Context, l *listLoader[uuid.UUID, relationArgs[K], Pg], group uuid.UUID, filter *F, convert func(F) resourcegroup.RelationFilter[K], limit, offset *int) (Pg, error) {
	var zero Pg
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return zero, err
	}
	skip := pageSkip(ctx)
	name, err := argsName(struct {
		Filter *F
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, skip})
	if err != nil {
		return zero, err
	}
	args := relationArgs[K]{Page: page, Skip: skip}
	if filter != nil {
		args.Filter = convert(*filter)
	}
	return l.load(ctx, group, name, args)
}

// resourceGroupStorageVolumeListRead reads the page of the storage volumes of each resource group of
// parents, with one list.
func (r *Resolver) resourceGroupStorageVolumeListRead(ctx context.Context, parents []uuid.UUID, args volumeArgs) (listPages[uuid.UUID, *gen.ResourceGroupStorageVolumePage], error) {
	in := resourcegroup.StorageVolumeListInput{Filter: args.Filter, Page: args.Page, Skip: args.Skip}
	for _, p := range parents {
		in.ResourceGroups = append(in.ResourceGroups, resourceGroupID(p))
	}
	res, err := r.ResourceGroupStorageVolumes.List(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.ResourceGroupStorageVolumePage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.ResourceGroupStorageVolumePage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.ResourceGroupID.UUID()] = resourceGroupStorageVolumePage(list.Page)
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, *gen.ResourceGroupStorageVolumePage]{Pages: pages, Failed: failed}, nil
}

// resourceGroupStorageVolumePage returns the page of the storage volumes under the resource group, through
// the loader of the request.
func (l *resourceGroupLoaders) resourceGroupStorageVolumePage(ctx context.Context, group uuid.UUID, filter *gen.ResourceGroupStorageVolumeFilter, limit, offset *int) (*gen.ResourceGroupStorageVolumePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	skip := pageSkip(ctx)
	name, err := argsName(struct {
		Filter *gen.ResourceGroupStorageVolumeFilter
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	args := volumeArgs{Page: page, Skip: skip}
	if filter != nil {
		args.Filter = resourceGroupStorageVolumeFilter(*filter)
	}
	return l.volumes.load(ctx, group, name, args)
}

// resourceGroup returns the resource group of an assignment, through the node loader of the
// request. A resource group that is missing or unreadable is not found.
func (l *resourceGroupLoaders) resourceGroup(ctx context.Context, id uuid.UUID) (*gen.ResourceGroup, error) {
	n, err := l.nodes.Load(ctx, nodeKey{First: id})
	if err != nil {
		return nil, err
	}
	if rg, ok := n.(*gen.ResourceGroup); ok && rg != nil {
		return rg, nil
	}
	return nil, errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.NotFound).WithMsg("resource group " + id.String() + " does not exist")
}

// resourceGroupSessions reads the page of the sessions of one resource group. The sessions are
// read as a global search with the resource group as one more condition, so a caller who may
// not search every session gets the error of that search.
func (r *Resolver) resourceGroupSessions(ctx context.Context, group uuid.UUID, filter *gen.SessionFilter, orderBy []*gen.SessionOrderBy, limit, offset *int) (*gen.SessionPage, error) {
	ops, err := r.sessions()
	if err != nil {
		return nil, err
	}
	in, err := sessionSearchInput(ctx, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	in.Filter = session.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &group}}
	if filter != nil {
		f, err := sessionFilter(gen.AdminSessionFilter{
			EntityID: filter.EntityID, Name: filter.Name, SessionType: filter.SessionType, Tier: filter.Tier,
			Priority: filter.Priority, IsPreemptible: filter.IsPreemptible, ClusterSize: filter.ClusterSize, Tag: filter.Tag,
			State: filter.State, DesiredState: filter.DesiredState, Result: filter.Result, NetworkType: filter.NetworkType,
			NetworkID: filter.NetworkID, ProjectID: filter.ProjectID, UserID: filter.UserID, ResourceGroupID: filter.ResourceGroupID,
			SessionGroupID: filter.SessionGroupID, ReplicaID: filter.ReplicaID, BatchTimeoutSec: filter.BatchTimeoutSec,
			RequestedStartsAt: filter.RequestedStartsAt, StartedAt: filter.StartedAt, TerminatedAt: filter.TerminatedAt,
			CreatedAt: filter.CreatedAt, UpdatedAt: filter.UpdatedAt,
		})
		if err != nil {
			return nil, err
		}
		in.Filter = session.Filter{And: []session.Filter{f, in.Filter}}
	}
	res, err := ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return r.sessionPage(ctx, ops, res)
}

// resourceGroupDeployments reads the page of the deployments of one resource group, as a global
// search with the resource group as one more condition.
func (r *Resolver) resourceGroupDeployments(ctx context.Context, group uuid.UUID, filter *gen.DeploymentFilter, orderBy []*gen.DeploymentOrderBy, limit, offset *int) (*gen.DeploymentPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := deployment.SearchInput{Page: page, Skip: pageSkip(ctx)}
	in.Filter = deployment.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &group}}
	if filter != nil {
		f, err := adminDeploymentFilter(gen.AdminDeploymentFilter{
			EntityID: filter.EntityID, Name: filter.Name, DomainID: filter.DomainID, ProjectID: filter.ProjectID,
			ResourceGroupID: filter.ResourceGroupID, CreatorID: filter.CreatorID, OwnerID: filter.OwnerID,
			DesiredState: filter.DesiredState, State: filter.State, Strategy: filter.Strategy, ReplicaCount: filter.ReplicaCount,
			DesiredReplicaCount: filter.DesiredReplicaCount, OpenToPublic: filter.OpenToPublic, URL: filter.URL, Tags: filter.Tags,
			CreatedAt: filter.CreatedAt, UpdatedAt: filter.UpdatedAt, TerminatedAt: filter.TerminatedAt,
		})
		if err != nil {
			return nil, err
		}
		in.Filter = deployment.Filter{And: []deployment.Filter{f, in.Filter}}
	}
	if orderBy != nil {
		in.Order = deploymentOrders(orderBy)
	}
	res, err := r.Deployments.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &gen.DeploymentPage{Items: make([]*gen.Deployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, deploymentNode(d))
	}
	return out, nil
}
