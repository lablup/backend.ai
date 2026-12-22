package resourcegroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// deploymentFilterCond turns a deployment filter into a condition: the conditions that are set
// apply together. It reads the fields of resourcegroup.DeploymentFilter only: no labels, no
// And, Or or Not and no filter on the relations of a deployment, which that filter does not
// have. Keep it the same as filterCond of internal/store/api/deployment/search.go.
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
	if f.ManagedBy != nil {
		add(sessionEnumCond(schema.DeploymentsManagedBy, f.ManagedBy, true))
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
		add(search.TimeNullable(schema.DeploymentsTerminatedAt, *f.TerminatedAt))
	}
	if f.Tags != nil {
		add(search.ArrayAny(schema.DeploymentsTags, *f.Tags))
	}
	if f.ReplicaCount != nil {
		add(search.Int(schema.DeploymentsReplicaCount, *f.ReplicaCount))
	}
	if f.DesiredReplicaCount != nil {
		add(search.IntNullable(schema.DeploymentsDesiredReplicaCount, *f.DesiredReplicaCount))
	}
	return search.And(cs...)
}

// deploymentRelationCond is the condition of the filter of the deployments of a resource group.
func deploymentRelationCond(f resourcegroup.DeploymentFilter) search.Cond {
	return deploymentFilterCond(deployment.Filter{
		ManagedBy: enumOf[deployment.Manager](f.ManagedBy),
		EntityID:  f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, DesiredState: enumOf[deployment.DesiredState](f.DesiredState),
		State: enumOf[deployment.State](f.State), Strategy: f.Strategy, OpenToPublic: f.OpenToPublic, URL: f.URL,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt, Tags: f.Tags,
		ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount,
	})
}

// enumOf is the enum filter f of the type T. A nil filter is nil. The values are not checked
// against T: the API layer has checked them, and a value that is not a member of T matches no row.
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
