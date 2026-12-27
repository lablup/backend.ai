package resolver

import (
	"context"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// resourceGroupTypeName is the GraphQL type name of a resource group, the type name of its
// Relay id.
const resourceGroupTypeName = "ResourceGroup"

func resourceGroupID(id uuid.UUID) entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](id)
}

func resourceGroupIDs(ids []uuid.UUID) []entity.ResourceGroupID {
	out := make([]entity.ResourceGroupID, len(ids))
	for i, id := range ids {
		out[i] = resourceGroupID(id)
	}
	return out
}

// resourceGroupNodes converts the resource groups and reads their resources in one call.
func (r *Resolver) resourceGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ResourceGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, resourceGroupID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceGroups.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	nodes, err := r.resourceGroupList(ctx, res.Successes, false)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ResourceGroup, len(nodes))
	for _, n := range nodes {
		found[n.EntityID] = n
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// resourceGroupList converts the resource groups to nodes and reads their resources in one
// call. After a write a resource group whose resources the acting user may not read has empty
// resources and its Forbidden error is added to the errors of the response.
func (r *Resolver) resourceGroupList(ctx context.Context, rgs []resourcegroup.ResourceGroup, afterWrite bool) ([]*gen.ResourceGroup, error) {
	out := make([]*gen.ResourceGroup, 0, len(rgs))
	if len(rgs) == 0 {
		return out, nil
	}
	ids := make([]entity.ResourceGroupID, len(rgs))
	for i, rg := range rgs {
		ids[i] = rg.ID
	}
	infos, err := r.ResourceGroups.Info(ctx, ids)
	if err != nil {
		return nil, err
	}
	if afterWrite {
		var denied []error
		if denied, err = resourcegroupapi.DeniedFailures(infos); err == nil {
			for _, d := range denied {
				graphql.AddError(ctx, d)
			}
		}
	} else {
		err = resourcegroupapi.FirstFailure(infos)
	}
	if err != nil {
		return nil, err
	}
	byID := resourcegroupapi.InfoByID(infos)
	for _, rg := range rgs {
		out = append(out, resourceGroupNode(rg, byID[rg.ID]))
	}
	return out, nil
}

func (r *Resolver) resourceGroupOne(ctx context.Context, rg resourcegroup.ResourceGroup, afterWrite bool) (*gen.ResourceGroup, error) {
	list, err := r.resourceGroupList(ctx, []resourcegroup.ResourceGroup{rg}, afterWrite)
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

func resourceGroupNode(rg resourcegroup.ResourceGroup, info resourcegroup.Info) *gen.ResourceGroup {
	out := &gen.ResourceGroup{
		ID:                  compat.EncodeID(resourceGroupTypeName, rg.ID),
		EntityID:            rg.ID.UUID(),
		Name:                rg.Name,
		Description:         rg.Description,
		IsActive:            rg.IsActive,
		IsPublic:            rg.IsPublic,
		IsDefault:           rg.IsDefault,
		UseHostNetwork:      rg.UseHostNetwork,
		NetworkDriver:       rg.NetworkDriver,
		SchedulingProfileID: rg.SchedulingProfileID.UUID(),
		AllowedSessionTypes: make([]gen.SessionType, len(rg.AllowedSessionTypes)),
		NodeLabelValues:     append([]string{}, rg.NodeLabelValues...),
		ResourceInfo: &gen.ResourceInfo{
			Capacity: resourceSlots(info.Capacity), Used: resourceSlots(info.Used),
			Free: resourceSlots(info.Free), MaxPerNode: resourceSlots(info.MaxPerNode),
			Devices: deviceModelCounts(info.Devices),
		},
		CreatedAt: rg.CreatedAt,
		UpdatedAt: rg.UpdatedAt,
	}
	if rg.SessionProfileID != nil {
		id := rg.SessionProfileID.UUID()
		out.SessionProfileID = &id
	}
	if rg.ExecutionEnvironmentID != nil {
		id := rg.ExecutionEnvironmentID.UUID()
		out.ExecutionEnvironmentID = &id
	}
	for i, t := range rg.AllowedSessionTypes {
		out.AllowedSessionTypes[i] = gen.SessionType(strings.ToUpper(string(t)))
	}
	return out
}

func resourceSlots(in []resourcegroup.Slot) []*gen.ResourceSlotQuantity {
	out := make([]*gen.ResourceSlotQuantity, len(in))
	for i, s := range in {
		out[i] = &gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: scalar.Decimal(s.Quantity)}
	}
	return out
}

func deviceModelCounts(in []resourcegroup.DeviceCount) []*gen.DeviceModelCount {
	out := make([]*gen.DeviceModelCount, len(in))
	for i, d := range in {
		out[i] = &gen.DeviceModelCount{Memory: scalar.Decimal(d.Memory), Total: int(d.Total), Free: int(d.Free)}
		if d.DeviceModelID != nil {
			id := d.DeviceModelID.UUID()
			out[i].DeviceModelID = &id
		}
	}
	return out
}

func (r *Resolver) resourceGroupPayload(ctx context.Context, res query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]) (*gen.PartialBulkResourceGroupPayload, error) {
	nodes, err := r.resourceGroupList(ctx, res.Successes, true)
	if err != nil {
		return nil, err
	}
	return resourceGroupPartial(nodes, res.Failed), nil
}

// resourceGroupPurged converts the resource groups a purge deleted. Their resources are not
// read: the groups no longer exist, and the acting user may not read them.
func resourceGroupPurged(res query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]) *gen.PartialBulkResourceGroupPayload {
	return resourceGroupPartial(emptyResourceGroupNodes(res.Successes), res.Failed)
}

// emptyResourceGroupNodes converts the resource groups with empty resources.
func emptyResourceGroupNodes(rgs []resourcegroup.ResourceGroup) []*gen.ResourceGroup {
	nodes := make([]*gen.ResourceGroup, len(rgs))
	for i, rg := range rgs {
		nodes[i] = resourceGroupNode(rg, resourcegroup.Info{})
	}
	return nodes
}

func resourceGroupPartial(nodes []*gen.ResourceGroup, failed []query.Failure[entity.ResourceGroupID]) *gen.PartialBulkResourceGroupPayload {
	out := &gen.PartialBulkResourceGroupPayload{Successes: nodes, Failed: make([]*gen.PartialBulkFailure, 0, len(failed))}
	for _, f := range failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err)})
	}
	return out
}

func resourceGroupCreateInput(in gen.CreateResourceGroupInput) resourcegroup.CreateInput {
	out := resourcegroup.CreateInput{
		Name: in.Name, Description: in.Description, IsActive: in.IsActive, IsPublic: in.IsPublic,
		IsDefault: in.IsDefault, UseHostNetwork: in.UseHostNetwork, NetworkDriver: in.NetworkDriver,
		AllowedSessionTypes: resourceGroupSessionTypes(in.AllowedSessionTypes),
		NodeLabelValues:     in.NodeLabelValues,
	}
	if in.ExecutionEnvironmentID != nil {
		id := entity.NewID[entity.ExecutionEnvironmentKind](*in.ExecutionEnvironmentID)
		out.ExecutionEnvironmentID = &id
	}
	if in.SchedulingProfileID != nil {
		id := entity.NewID[entity.SchedulingProfileKind](*in.SchedulingProfileID)
		out.SchedulingProfileID = &id
	}
	if in.SessionProfileID != nil {
		id := entity.NewID[entity.SessionProfileKind](*in.SessionProfileID)
		out.SessionProfileID = &id
	}
	return out
}

// resourceGroupUpdateInput converts an update input. A field left out is omitted; a
// description, a network driver, a session profile and an execution environment sent as null
// are cleared.
func resourceGroupUpdateInput(in gen.UpdateResourceGroupInput) resourcegroup.UpdateInput {
	out := resourcegroup.UpdateInput{
		IsActive: in.IsActive, IsPublic: in.IsPublic, IsDefault: in.IsDefault, UseHostNetwork: in.UseHostNetwork,
		AllowedSessionTypes: resourceGroupSessionTypes(in.AllowedSessionTypes),
		NodeLabelValues:     in.NodeLabelValues,
	}
	if v, ok := in.ExecutionEnvironmentID.ValueOK(); ok {
		if v == nil {
			out.ExecutionEnvironmentID = patch.Null[entity.ExecutionEnvironmentID]()
		} else {
			out.ExecutionEnvironmentID = patch.Set(entity.NewID[entity.ExecutionEnvironmentKind](*v))
		}
	}
	if v, ok := in.Description.ValueOK(); ok {
		if v == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*v)
		}
	}
	if v, ok := in.NetworkDriver.ValueOK(); ok {
		if v == nil {
			out.NetworkDriver = patch.Null[string]()
		} else {
			out.NetworkDriver = patch.Set(*v)
		}
	}
	if v, ok := in.SessionProfileID.ValueOK(); ok {
		if v == nil {
			out.SessionProfileID = patch.Null[entity.SessionProfileID]()
		} else {
			out.SessionProfileID = patch.Set(entity.NewID[entity.SessionProfileKind](*v))
		}
	}
	if in.SchedulingProfileID != nil {
		id := entity.NewID[entity.SchedulingProfileKind](*in.SchedulingProfileID)
		out.SchedulingProfileID = &id
	}
	return out
}

func resourceGroupSessionTypes(in []gen.SessionType) []resourcegroup.SessionType {
	if in == nil {
		return nil
	}
	out := make([]resourcegroup.SessionType, len(in))
	for i, t := range in {
		out[i] = resourcegroup.SessionType(strings.ToLower(string(t)))
	}
	return out
}

func resourceGroupOrders(keys []*gen.ResourceGroupOrderBy) []query.Order[resourcegroup.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourcegroup.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[resourcegroup.OrderField]{Field: resourcegroup.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[resourcegroup.OrderField]{Field: resourcegroup.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func resourceGroupGroups(g *gen.ResourceGroupGroupBy) ([]query.Group[resourcegroup.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[resourcegroup.GroupField]
	if g.SchedulingProfileID != nil {
		out = append(out, query.Group[resourcegroup.GroupField]{Field: resourcegroup.GroupSchedulingProfile})
	}
	if g.IsActive != nil {
		out = append(out, query.Group[resourcegroup.GroupField]{Field: resourcegroup.GroupIsActive})
	}
	if g.IsPublic != nil {
		out = append(out, query.Group[resourcegroup.GroupField]{Field: resourcegroup.GroupIsPublic})
	}
	return out, nil
}

func resourceGroupAggregateOrders(keys []*gen.ResourceGroupAggregateOrderBy) ([]query.Order[resourcegroup.AggregatePart], error) {
	if keys == nil {
		return nil, nil
	}
	out := make([]query.Order[resourcegroup.AggregatePart], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.IsActive != nil:
			out = append(out, query.Order[resourcegroup.AggregatePart]{Field: resourcegroup.PartIsActive, Direction: orderDirection(*k.IsActive)})
		case k.IsPublic != nil:
			out = append(out, query.Order[resourcegroup.AggregatePart]{Field: resourcegroup.PartIsPublic, Direction: orderDirection(*k.IsPublic)})
		case k.SchedulingProfileID != nil:
			out = append(out, query.Order[resourcegroup.AggregatePart]{Field: resourcegroup.PartSchedulingProfile, Direction: orderDirection(*k.SchedulingProfileID)})
		case k.Count != nil:
			out = append(out, query.Order[resourcegroup.AggregatePart]{Field: resourcegroup.PartCount, Direction: orderDirection(*k.Count)})
		}
	}
	return out, nil
}

func resourceGroupAggregate(groups []query.Group[resourcegroup.GroupField], res query.AggregateResult) *gen.ResourceGroupAggregate {
	out := &gen.ResourceGroupAggregate{
		Total:  &gen.ResourceGroupAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ResourceGroupAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ResourceGroupGroupKey{}
		for i, f := range groups {
			switch f.Field {
			case resourcegroup.GroupSchedulingProfile:
				key.SchedulingProfileID = g.Keys[i].UUID
			case resourcegroup.GroupIsActive:
				key.IsActive = g.Keys[i].Bool
			case resourcegroup.GroupIsPublic:
				key.IsPublic = g.Keys[i].Bool
			}
		}
		out.Groups = append(out.Groups, &gen.ResourceGroupAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func resourceGroupFilter(f gen.AdminResourceGroupFilter) (resourcegroup.Filter, error) {
	out := resourcegroup.Filter{
		EntityID: uuidFilter(f.EntityID), IsActive: f.IsActive, IsPublic: f.IsPublic, IsDefault: f.IsDefault,
		SchedulingProfileID: uuidFilter(f.SchedulingProfileID), SessionProfileID: uuidFilter(f.SessionProfileID),
		CreatedAt: timeFilter(f.CreatedAt),
	}
	var err error
	out.Name = stringFilter(f.Name)
	out.Description = stringFilter(f.Description)
	out.Labels = entityLabelRelationFilter(f.Labels)
	if err = resourceGroupRelations(&out, f.Domains, f.Projects, f.Users, f.Sessions, f.Deployments); err != nil {
		return out, err
	}
	if out.And, err = nestedResourceGroupFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedResourceGroupFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedResourceGroupFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

// resourceGroupRelations sets the filters on the domains, projects, users, sessions and
// deployments of the resource group. A filter that is not set stays nil.
func resourceGroupRelations(out *resourcegroup.Filter, domains *gen.DomainResourceGroupRelationFilter, projects *gen.ProjectResourceGroupRelationFilter, users *gen.UserResourceGroupRelationFilter, sessions *gen.SessionRelationFilter, deployments *gen.DeploymentRelationFilter) error {
	var err error
	if d := domains; d != nil {
		if out.Domains, err = deploymentRelation(d.Some, d.Every, d.None, d.Exists, func(v gen.DomainResourceGroupFilter) (resourcegroup.RelationFilter[entity.DomainKind], error) {
			return domainResourceGroupFilter(v), nil
		}); err != nil {
			return err
		}
	}
	if p := projects; p != nil {
		if out.Projects, err = deploymentRelation(p.Some, p.Every, p.None, p.Exists, func(v gen.ProjectResourceGroupFilter) (resourcegroup.RelationFilter[entity.ProjectKind], error) {
			return projectResourceGroupFilter(v), nil
		}); err != nil {
			return err
		}
	}
	if u := users; u != nil {
		if out.Users, err = deploymentRelation(u.Some, u.Every, u.None, u.Exists, func(v gen.UserResourceGroupFilter) (resourcegroup.RelationFilter[entity.UserKind], error) {
			return userResourceGroupFilter(v), nil
		}); err != nil {
			return err
		}
	}
	if s := sessions; s != nil {
		if out.Sessions, err = deploymentRelation(s.Some, s.Every, s.None, s.Exists, resourceGroupSessionFilter); err != nil {
			return err
		}
	}
	if d := deployments; d != nil {
		if out.Deployments, err = deploymentRelation(d.Some, d.Every, d.None, d.Exists, func(v gen.DeploymentFilter) (resourcegroup.DeploymentFilter, error) {
			return resourceGroupDeploymentFilter(baseDeploymentFilter(v)), nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// resourceGroupSessionFilter converts the filter of the sessions of a resource group.
func resourceGroupSessionFilter(f gen.SessionFilter) (resourcegroup.SessionFilter, error) {
	v, err := nestedSessionFilter(f)
	if err != nil {
		return resourcegroup.SessionFilter{}, err
	}
	return resourcegroup.SessionFilter{
		EntityID: v.EntityID, Name: v.Name, Kind: enumString(v.Kind), IsPreemptible: v.IsPreemptible, Tag: v.Tag,
		State: enumString(v.State), DesiredState: enumString(v.DesiredState), Result: enumString(v.Result),
		NetworkType: enumString(v.NetworkType), NetworkID: v.NetworkID, ProjectID: v.ProjectID, UserID: v.UserID,
		ResourceGroupID: v.ResourceGroupID, SessionGroupID: v.SessionGroupID, ReplicaID: v.ReplicaID,
		RequestedStartsAt: v.RequestedStartsAt, StartedAt: v.StartedAt, TerminatedAt: v.TerminatedAt,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, Tier: v.Tier, Priority: v.Priority,
		ClusterSize: v.ClusterSize, BatchTimeoutSec: v.BatchTimeoutSec,
	}, nil
}

// resourceGroupDeploymentFilter converts the filter of the deployments of a resource group.
func resourceGroupDeploymentFilter(v deployment.Filter) resourcegroup.DeploymentFilter {
	return resourcegroup.DeploymentFilter{
		EntityID: v.EntityID, Name: v.Name, DomainID: v.DomainID, ProjectID: v.ProjectID, ResourceGroupID: v.ResourceGroupID,
		CreatorID: v.CreatorID, OwnerID: v.OwnerID, ManagedBy: enumString(v.ManagedBy), DesiredState: enumString(v.DesiredState), State: enumString(v.State),
		Strategy: v.Strategy, OpenToPublic: v.OpenToPublic, URL: v.URL, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		TerminatedAt: v.TerminatedAt, Tags: v.Tags, ReplicaCount: v.ReplicaCount, DesiredReplicaCount: v.DesiredReplicaCount,
	}
}

// enumString is the enum filter f with the values as strings. A nil filter is nil.
func enumString[T ~string](f *query.EnumFilter[T]) *query.EnumFilter[string] {
	if f == nil {
		return nil
	}
	out := &query.EnumFilter[string]{}
	if f.Equals != nil {
		v := string(*f.Equals)
		out.Equals = &v
	}
	if f.NotEquals != nil {
		v := string(*f.NotEquals)
		out.NotEquals = &v
	}
	for _, v := range f.In {
		out.In = append(out.In, string(v))
	}
	for _, v := range f.NotIn {
		out.NotIn = append(out.NotIn, string(v))
	}
	return out
}

func nestedResourceGroupFilters(list []*gen.AdminResourceGroupFilter) ([]resourcegroup.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcegroup.Filter, len(list))
	for i, f := range list {
		c, err := resourceGroupFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
