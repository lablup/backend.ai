package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// modelSearchInput converts the arguments of a search of model deployments.
func modelSearchInput(ctx context.Context, filter *gen.AdminModelDeploymentFilter, orderBy []*gen.ModelDeploymentOrderBy, args pageinput.Args) (deployment.ModelSearchInput, error) {
	page, err := args.Page()
	if err != nil {
		return deployment.ModelSearchInput{}, err
	}
	in := deployment.ModelSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = modelDeploymentFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		keys := make([]*gen.DeploymentOrderBy, len(orderBy))
		for i, k := range orderBy {
			converted := gen.DeploymentOrderBy(*k)
			keys[i] = &converted
		}
		in.Order = deploymentOrders(keys)
	}
	return in, nil
}

// modelDeploymentFilter converts a filter of model deployments. The fields of the deployment
// are converted as the deployment search converts them.
func modelDeploymentFilter(f gen.AdminModelDeploymentFilter) (deployment.ModelFilter, error) {
	out := deployment.ModelFilter{EntityID: uuidFilter(f.EntityID), CreatedAt: timeFilter(f.CreatedAt)}
	var err error
	if out.Deployment, err = adminDeploymentFilter(gen.AdminDeploymentFilter{
		Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID, CreatorID: f.CreatorID,
		OwnerID: f.OwnerID, DesiredState: f.DesiredState, State: f.State, Strategy: f.Strategy, ReplicaCount: f.ReplicaCount,
		DesiredReplicaCount: f.DesiredReplicaCount, OpenToPublic: f.OpenToPublic, URL: f.URL, Tags: f.Tags, UpdatedAt: f.UpdatedAt,
		TerminatedAt: f.TerminatedAt,
	}); err != nil {
		return out, err
	}
	if r := f.CurrentRevision; r != nil {
		out.CurrentRevision = relationOf(r.Exists, r.Some, r.Every, r.None, func(v gen.ModelRevisionFilter) deployment.ModelRevisionFilter {
			return deployment.ModelRevisionFilter{ModelVFolderID: uuidFilter(v.ModelVfolderID), RuntimeVariantID: uuidFilter(v.RuntimeVariantID)}
		})
	}
	for _, l := range []struct {
		src []*gen.AdminModelDeploymentFilter
		dst *[]deployment.ModelFilter
	}{{f.And, &out.And}, {f.Or, &out.Or}, {f.Not, &out.Not}} {
		if l.src == nil {
			continue
		}
		list := make([]deployment.ModelFilter, len(l.src))
		for i, c := range l.src {
			if list[i], err = modelDeploymentFilter(*c); err != nil {
				return out, err
			}
		}
		*l.dst = list
	}
	return out, nil
}

// adminModelOf copies a scoped filter to the admin filter: they hold the same fields.
func adminModelOf(f *gen.ScopedModelDeploymentFilter) *gen.AdminModelDeploymentFilter {
	if f == nil {
		return nil
	}
	out := &gen.AdminModelDeploymentFilter{
		EntityID: f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, DesiredState: f.DesiredState, State: f.State, Strategy: f.Strategy,
		ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount, OpenToPublic: f.OpenToPublic, URL: f.URL,
		Tags: f.Tags, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt, CurrentRevision: f.CurrentRevision,
	}
	for _, l := range []struct {
		src []*gen.ScopedModelDeploymentFilter
		dst *[]*gen.AdminModelDeploymentFilter
	}{{f.And, &out.And}, {f.Or, &out.Or}, {f.Not, &out.Not}} {
		if l.src == nil {
			continue
		}
		list := make([]*gen.AdminModelDeploymentFilter, len(l.src))
		for i, c := range l.src {
			list[i] = adminModelOf(c)
		}
		*l.dst = list
	}
	return out
}

// modelAggregateInput converts the arguments of an aggregate of model deployments.
func modelAggregateInput(filter *gen.AdminModelDeploymentFilter, groupBy *gen.ModelDeploymentGroupBy, orderBy []*gen.ModelDeploymentAggregateOrderBy, limit *int) (deployment.ModelAggregateInput, error) {
	in := deployment.ModelAggregateInput{Limit: limit}
	var err error
	if filter != nil {
		if in.Filter, err = modelDeploymentFilter(*filter); err != nil {
			return in, err
		}
	}
	if groupBy != nil {
		g := gen.DeploymentGroupBy(*groupBy)
		if in.GroupBy, err = deploymentGroups(&g); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		keys := make([]*gen.DeploymentAggregateOrderBy, len(orderBy))
		for i, k := range orderBy {
			converted := gen.DeploymentAggregateOrderBy(*k)
			keys[i] = &converted
		}
		in.Order = deploymentAggregateOrders(keys)
	}
	return in, nil
}

func modelDeploymentPage(res query.Result[deployment.ModelDeployment]) *gen.ModelDeploymentPage {
	out := &gen.ModelDeploymentPage{Items: make([]*gen.ModelDeployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, m := range res.Items {
		out.Items = append(out.Items, modelDeploymentNode(m))
	}
	return out
}

func modelDeploymentAggregate(groups []query.Group[deployment.GroupField], res query.AggregateResult) *gen.ModelDeploymentAggregate {
	out := &gen.ModelDeploymentAggregate{
		Total:  &gen.ModelDeploymentAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ModelDeploymentAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := gen.ModelDeploymentGroupKey(*deploymentGroupKey(groups, g.Keys))
		out.Groups = append(out.Groups, &gen.ModelDeploymentAggregateGroup{Key: &key, Count: g.Values.Count})
	}
	return out
}

func scopedModelDeploymentAggregates(groups []query.Group[deployment.GroupField], res []deployment.ScopedAggregate) []*gen.ScopedModelDeploymentAggregate {
	out := make([]*gen.ScopedModelDeploymentAggregate, len(res))
	for i, a := range res {
		scope := gen.ModelDeploymentAggregateScope(*deploymentAggregateScope(a.Scope))
		item := &gen.ScopedModelDeploymentAggregate{Scope: &scope, Groups: []*gen.ModelDeploymentAggregateGroup{}}
		if a.Err != nil {
			msg := deploymentapi.FailureMessage(a.Err)
			item.Error = &msg
		} else {
			agg := modelDeploymentAggregate(groups, a.Result)
			item.Total, item.Groups = agg.Total, agg.Groups
		}
		out[i] = item
	}
	return out
}
