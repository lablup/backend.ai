package resourcegroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// deploymentFilterCond turns a deployment filter into a condition: the conditions that are set
// apply together. The filter of the relations of a deployment is not read, as the filter of the
// deployments of a resource group has none. Keep it the same as filterCond of
// internal/store/api/deployment/search.go.
func deploymentFilterCond(f deployment.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(sessionUUIDCond(schema.DeploymentsID, *f.EntityID, false))
	}
	if f.Name != nil {
		add(search.Match(schema.DeploymentsName, *f.Name))
	}
	if f.DomainID != nil {
		add(sessionUUIDCond(schema.DeploymentsDomainID, *f.DomainID, false))
	}
	if f.ProjectID != nil {
		add(sessionUUIDCond(schema.DeploymentsProjectID, *f.ProjectID, false))
	}
	if f.ResourceGroupID != nil {
		add(sessionUUIDCond(schema.DeploymentsResourceGroupID, *f.ResourceGroupID, false))
	}
	if f.CreatorID != nil {
		add(sessionUUIDCond(schema.DeploymentsCreatorID, *f.CreatorID, true))
	}
	if f.OwnerID != nil {
		add(sessionUUIDCond(schema.DeploymentsOwnerID, *f.OwnerID, false))
	}
	if f.DesiredState != nil {
		add(sessionEnumCond(schema.DeploymentsDesiredState, f.DesiredState, false))
	}
	if f.State != nil {
		add(sessionEnumCond(schema.DeploymentsState, f.State, false))
	}
	if f.Strategy != nil {
		add(search.Match(schema.DeploymentsStrategy, *f.Strategy))
	}
	if f.OpenToPublic != nil {
		add(search.Eq(schema.DeploymentsOpenToPublic, *f.OpenToPublic))
	}
	if f.URL != nil {
		add(search.MatchNullable(schema.DeploymentsURL, *f.URL))
	}
	if f.CreatedAt != nil {
		add(search.Time(schema.DeploymentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		add(search.Time(schema.DeploymentsUpdatedAt, *f.UpdatedAt))
	}
	if f.TerminatedAt != nil {
		add(sessionTimeCond(schema.DeploymentsTerminatedAt, *f.TerminatedAt, true))
	}
	if f.Tags != nil {
		add(search.ArrayAny(schema.DeploymentsTags, *f.Tags))
	}
	if f.ReplicaCount != nil {
		add(search.Int(schema.DeploymentsReplicaCount, *f.ReplicaCount))
	}
	if f.DesiredReplicaCount != nil {
		add(search.Int(schema.DeploymentsDesiredReplicaCount, *f.DesiredReplicaCount))
	}
	if f.Labels != nil {
		add(search.Labels(deployment.Type(), *f.Labels))
	}
	nested := func(list []deployment.Filter) []search.Cond {
		out := make([]search.Cond, len(list))
		for i, n := range list {
			out[i] = deploymentFilterCond(n)
		}
		return out
	}
	if f.And != nil {
		add(search.And(nested(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(nested(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(nested(f.Not)...)))
	}
	return search.And(cs...)
}

// deploymentRelationCond is the condition of the filter of the deployments of a resource group.
func deploymentRelationCond(f resourcegroup.DeploymentFilter) search.Cond {
	return deploymentFilterCond(deployment.Filter{
		EntityID: f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, DesiredState: enumOf[deployment.DesiredState](f.DesiredState),
		State: enumOf[deployment.State](f.State), Strategy: f.Strategy, OpenToPublic: f.OpenToPublic, URL: f.URL,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt, Tags: f.Tags,
		ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount,
	})
}

// enumOf is the enum filter f of the type T. A nil filter is nil.
func enumOf[T ~string](f *query.EnumFilter[string]) *query.EnumFilter[T] {
	if f == nil {
		return nil
	}
	out := &query.EnumFilter[T]{}
	if f.Equals != nil {
		v := T(*f.Equals)
		out.Equals = &v
	}
	if f.NotEquals != nil {
		v := T(*f.NotEquals)
		out.NotEquals = &v
	}
	for _, v := range f.In {
		out.In = append(out.In, T(v))
	}
	for _, v := range f.NotIn {
		out.NotIn = append(out.NotIn, T(v))
	}
	return out
}
