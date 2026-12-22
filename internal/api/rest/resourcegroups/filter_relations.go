package resourcegroupsrest

import (
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// relationFilters are the filters on the domains, projects, users, sessions and deployments of
// a resource group, as the admin filter and the scoped filter carry them.
type relationFilters struct {
	domains     *gen.DomainResourceGroupRelationFilter
	projects    *gen.ProjectResourceGroupRelationFilter
	users       *gen.UserResourceGroupRelationFilter
	sessions    *gen.SessionRelationFilter
	deployments *gen.DeploymentRelationFilter
}

// setRelations sets the relation filters of out. A filter that is not set stays nil.
func setRelations(out *resourcegroup.Filter, r relationFilters) error {
	var err error
	if d := r.domains; d != nil {
		if out.Domains, err = relation(query.Relation[gen.DomainResourceGroupFilter]{Some: d.Some, Every: d.Every, None: d.None, Exists: d.Exists}, func(v gen.DomainResourceGroupFilter) (resourcegroup.RelationFilter[entity.DomainKind], error) {
			return resourcegroup.RelationFilter[entity.DomainKind]{
				ScopeID: restfilter.UUID((*restfilter.UUIDInput)(v.DomainId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(v.ResourceGroupId)),
			}, nil
		}); err != nil {
			return err
		}
	}
	if p := r.projects; p != nil {
		if out.Projects, err = relation(query.Relation[gen.ProjectResourceGroupFilter]{Some: p.Some, Every: p.Every, None: p.None, Exists: p.Exists}, func(v gen.ProjectResourceGroupFilter) (resourcegroup.RelationFilter[entity.ProjectKind], error) {
			return resourcegroup.RelationFilter[entity.ProjectKind]{
				ScopeID: restfilter.UUID((*restfilter.UUIDInput)(v.ProjectId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(v.ResourceGroupId)),
			}, nil
		}); err != nil {
			return err
		}
	}
	if u := r.users; u != nil {
		if out.Users, err = relation(query.Relation[gen.UserResourceGroupFilter]{Some: u.Some, Every: u.Every, None: u.None, Exists: u.Exists}, func(v gen.UserResourceGroupFilter) (resourcegroup.RelationFilter[entity.UserKind], error) {
			return resourcegroup.RelationFilter[entity.UserKind]{
				ScopeID: restfilter.UUID((*restfilter.UUIDInput)(v.UserId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(v.ResourceGroupId)),
			}, nil
		}); err != nil {
			return err
		}
	}
	if s := r.sessions; s != nil {
		if out.Sessions, err = relation(query.Relation[gen.SessionFilter]{Some: s.Some, Every: s.Every, None: s.None, Exists: s.Exists}, sessionFilter); err != nil {
			return err
		}
	}
	if d := r.deployments; d != nil {
		if out.Deployments, err = relation(query.Relation[gen.DeploymentFilter]{Some: d.Some, Every: d.Every, None: d.None, Exists: d.Exists}, deploymentFilter); err != nil {
			return err
		}
	}
	return nil
}

// relation converts a relation filter: conv converts the filter of one mode.
func relation[I, O any](in query.Relation[I], conv func(I) (O, error)) (*query.Relation[O], error) {
	out := &query.Relation[O]{Exists: in.Exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{in.Some, &out.Some}, {in.Every, &out.Every}, {in.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := conv(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

func sessionFilter(f gen.SessionFilter) (resourcegroup.SessionFilter, error) {
	out := resourcegroup.SessionFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsPreemptible: f.IsPreemptible,
		NetworkID: restfilter.UUID((*restfilter.UUIDInput)(f.NetworkId)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		SessionGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionGroupId)), ReplicaID: restfilter.UUID((*restfilter.UUIDInput)(f.ReplicaId)),
		RequestedStartsAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.RequestedStartsAt)),
		StartedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.StartedAt)),
		TerminatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Name:              restfilter.String((*restfilter.StringInput)(f.Name)), Tag: restfilter.String((*restfilter.StringInput)(f.Tag)),
		Tier: restfilter.Int((*restfilter.IntInput)(f.Tier)), Priority: restfilter.Int((*restfilter.IntInput)(f.Priority)),
		ClusterSize: restfilter.Int((*restfilter.IntInput)(f.ClusterSize)), BatchTimeoutSec: restfilter.Int((*restfilter.IntInput)(f.BatchTimeoutSec)),
	}
	var err error
	if out.Kind, err = restfilter.EnumFilter[gen.SessionType, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionType])(f.SessionType)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.SessionState, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.SessionDesiredState, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	if out.Result, err = restfilter.EnumFilter[gen.SessionResult, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionResult])(f.Result)); err != nil {
		return out, err
	}
	out.NetworkType, err = restfilter.EnumFilter[gen.SessionNetworkType, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionNetworkType])(f.NetworkType))
	return out, err
}

func deploymentFilter(f gen.DeploymentFilter) (resourcegroup.DeploymentFilter, error) {
	out := resourcegroup.DeploymentFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		DomainID: restfilter.UUID((*restfilter.UUIDInput)(f.DomainId)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)), CreatorID: restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId)),
		OwnerID: restfilter.UUID((*restfilter.UUIDInput)(f.OwnerId)), Strategy: restfilter.String((*restfilter.StringInput)(f.Strategy)),
		OpenToPublic: f.OpenToPublic, URL: restfilter.String((*restfilter.StringInput)(f.Url)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		TerminatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)), Tags: restfilter.String((*restfilter.StringInput)(f.Tags)),
		ReplicaCount: restfilter.Int((*restfilter.IntInput)(f.ReplicaCount)), DesiredReplicaCount: restfilter.Int((*restfilter.IntInput)(f.DesiredReplicaCount)),
	}
	var err error
	if out.ManagedBy, err = restfilter.EnumFilter[gen.DeploymentManager, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentManager])(f.ManagedBy)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.DeploymentState, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentState])(f.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.DeploymentDesiredState, string](resourcegroupapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentDesiredState])(f.DesiredState))
	return out, err
}
