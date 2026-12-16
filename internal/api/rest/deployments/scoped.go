package deploymentsrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ScopedSearchDeployments reads one page of the deployments of the scopes named.
func (h *Handler) ScopedSearchDeployments(ctx context.Context, req gen.ScopedSearchDeploymentsRequestObject) (gen.ScopedSearchDeploymentsResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Filter, b.OrderBy, b.Limit, b.Offset)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, scopeOf(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchDeployments200JSONResponse(page(res)), nil
}

// MySearchDeployments reads one page of the deployments the acting user owns.
func (h *Handler) MySearchDeployments(ctx context.Context, req gen.MySearchDeploymentsRequestObject) (gen.MySearchDeploymentsResponseObject, error) {
	var in deployment.SearchInput
	var err error
	if b := req.Body; b != nil {
		if in, err = scopedInput(b.Filter, b.OrderBy, b.Limit, b.Offset); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchDeployments200JSONResponse(page(res)), nil
}

func page(res query.Result[deployment.Deployment]) gen.DeploymentPage {
	out := gen.DeploymentPage{Items: make([]gen.Deployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, response(d))
	}
	return out
}

func scopedInput(f *gen.ScopedDeploymentFilter, o *[]gen.DeploymentOrderBy, limit, offset *int) (deployment.SearchInput, error) {
	var in deployment.SearchInput
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if f != nil {
		if in.Filter, err = adminFilter(adminOf(*f)); err != nil {
			return in, err
		}
	}
	if o != nil {
		if in.Order, err = orders(*o); err != nil {
			return in, err
		}
	}
	return in, nil
}

// adminOf copies a scoped filter to the admin filter: they hold the same fields.
func adminOf(f gen.ScopedDeploymentFilter) gen.AdminDeploymentFilter {
	out := gen.AdminDeploymentFilter{
		Agents: f.Agents, CreatedAt: f.CreatedAt, CreatorId: f.CreatorId, DesiredReplicaCount: f.DesiredReplicaCount,
		DesiredState: f.DesiredState, DomainId: f.DomainId, Id: f.Id, Labels: f.Labels, Name: f.Name,
		OpenToPublic: f.OpenToPublic, OwnerId: f.OwnerId, ProjectId: f.ProjectId, ReplicaCount: f.ReplicaCount,
		Replicas: f.Replicas, ResourceGroupId: f.ResourceGroupId, Revisions: f.Revisions, State: f.State,
		Strategy: f.Strategy, Tags: f.Tags, TerminatedAt: f.TerminatedAt, UpdatedAt: f.UpdatedAt, Url: f.Url,
	}
	out.AND, out.OR, out.NOT = adminList(f.AND), adminList(f.OR), adminList(f.NOT)
	return out
}

func adminList(l *[]gen.ScopedDeploymentFilter) *[]gen.AdminDeploymentFilter {
	if l == nil {
		return nil
	}
	out := make([]gen.AdminDeploymentFilter, len(*l))
	for i, f := range *l {
		out[i] = adminOf(f)
	}
	return &out
}

func scopeOf(s gen.DeploymentScope) deployment.Scope {
	var out deployment.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out.Domains = append(out.Domains, entity.NewID[entity.DomainKind](id))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out.Projects = append(out.Projects, entity.NewID[entity.ProjectKind](id))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out.Users = append(out.Users, entity.NewID[entity.UserKind](id))
		}
	}
	return out
}

// ListDeploymentStrategies lists the strategies the server offers.
func (h *Handler) ListDeploymentStrategies(context.Context, gen.ListDeploymentStrategiesRequestObject) (gen.ListDeploymentStrategiesResponseObject, error) {
	list := deployment.Strategies()
	out := gen.DeploymentStrategyList{Items: make([]gen.DeploymentStrategy, len(list))}
	for i, st := range list {
		out.Items[i] = gen.DeploymentStrategy{Name: st.Name, SettingsSchema: st.SettingsSchema}
	}
	return gen.ListDeploymentStrategies200JSONResponse(out), nil
}

// AdminAggregateDeployments counts the deployments in total and for each group.
func (h *Handler) AdminAggregateDeployments(ctx context.Context, req gen.AdminAggregateDeploymentsRequestObject) (gen.AdminAggregateDeploymentsResponseObject, error) {
	in := deployment.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if err := aggregateParts(&in, b.GroupBy, b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateDeployments200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// ScopedAggregateDeployments counts the deployments of each scope named, in total and for
// each group. A scope the caller may not read has an error and no values.
func (h *Handler) ScopedAggregateDeployments(ctx context.Context, req gen.ScopedAggregateDeploymentsRequestObject) (gen.ScopedAggregateDeploymentsResponseObject, error) {
	b := req.Body
	in := deployment.AggregateInput{Limit: b.Limit}
	var err error
	if b.Filter != nil {
		if in.Filter, err = adminFilter(adminOf(*b.Filter)); err != nil {
			return nil, err
		}
	}
	if err := aggregateParts(&in, b.GroupBy, b.OrderBy); err != nil {
		return nil, err
	}
	scopes := make([]deployment.Scope, len(b.Scope))
	for i, s := range b.Scope {
		scopes[i] = aggregateScope(s)
	}
	res, err := h.ops.ScopedAggregate(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	out := gen.ScopedDeploymentAggregateList{Items: make([]gen.ScopedDeploymentAggregate, len(res))}
	for i, r := range res {
		item := gen.ScopedDeploymentAggregate{Scope: gen.DeploymentAggregateScope{DomainId: first(r.Scope.Domains), ProjectId: first(r.Scope.Projects), UserId: first(r.Scope.Users)}, Groups: []gen.DeploymentAggregateGroup{}}
		if r.Err != nil {
			msg := deploymentapi.FailureMessage(r.Err)
			item.Error = &msg
		} else {
			agg := aggregateResult(in.GroupBy, r.Result)
			item.Total, item.Groups = &agg.Total, agg.Groups
		}
		out.Items[i] = item
	}
	return gen.ScopedAggregateDeployments200JSONResponse(out), nil
}

func first[K entity.Kind](ids []entity.ID[K]) *openapi_types.UUID {
	if len(ids) == 0 {
		return nil
	}
	id := ids[0].UUID()
	return &id
}

func aggregateScope(s gen.DeploymentAggregateScopeInput) deployment.Scope {
	var out deployment.Scope
	switch {
	case s.DomainId != nil:
		out.Domains = []entity.DomainID{entity.NewID[entity.DomainKind](*s.DomainId)}
	case s.ProjectId != nil:
		out.Projects = []entity.ProjectID{entity.NewID[entity.ProjectKind](*s.ProjectId)}
	case s.UserId != nil:
		out.Users = []entity.UserID{entity.NewID[entity.UserKind](*s.UserId)}
	}
	return out
}

// aggregateParts sets the group fields and the order keys of a request on in.
func aggregateParts(in *deployment.AggregateInput, g *gen.DeploymentGroupBy, o *[]gen.DeploymentAggregateOrderBy) error {
	var err error
	if in.GroupBy, err = aggregateGroups(g); err != nil {
		return err
	}
	if o != nil {
		in.Order, err = aggregateOrders(*o)
	}
	return err
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.DeploymentGroupBy) ([]query.Group[deployment.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[deployment.GroupField]
	for _, e := range []struct {
		field deployment.GroupField
		group *gen.EnumGroup
	}{{deployment.GroupByState, g.State}, {deployment.GroupByDesiredState, g.DesiredState}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, deploymentapi.InvalidFilter("include_empty is not supported")
		}
		out = append(out, query.Group[deployment.GroupField]{Field: e.field})
	}
	if g.Strategy != nil {
		if g.Strategy.IncludeNull != nil && *g.Strategy.IncludeNull {
			return nil, deploymentapi.InvalidFilter("include_null is not supported")
		}
		out = append(out, query.Group[deployment.GroupField]{Field: deployment.GroupByStrategy})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[deployment.GroupField]{Field: deployment.GroupByCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func aggregateInterval(i gen.AggregateInterval) query.Interval {
	switch i {
	case gen.Hour:
		return query.Hour
	case gen.Week:
		return query.Week
	case gen.Month:
		return query.Month
	case gen.Day:
		return query.Day
	}
	return query.Day
}

func aggregateOrders(keys []gen.DeploymentAggregateOrderBy) ([]query.Order[deployment.AggregatePart], error) {
	out := make([]query.Order[deployment.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part deployment.AggregatePart
			dir  *gen.OrderDirection
		}{
			{deployment.PartState, k.State}, {deployment.PartDesiredState, k.DesiredState}, {deployment.PartStrategy, k.Strategy},
			{deployment.PartCreatedAt, k.CreatedAt}, {deployment.PartCount, k.Count},
		} {
			if e.dir != nil {
				d, err := restfilter.Direction(deploymentapi.InvalidFilter, *e.dir)
				if err != nil {
					return nil, err
				}
				out = append(out, query.Order[deployment.AggregatePart]{Field: e.part, Direction: d})
			}
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[deployment.GroupField], res query.AggregateResult) gen.DeploymentAggregate {
	out := gen.DeploymentAggregate{
		Total:  gen.DeploymentAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.DeploymentAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.DeploymentAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[deployment.GroupField], keys []query.GroupKey) gen.DeploymentGroupKey {
	var out gen.DeploymentGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case deployment.GroupByState:
			out.State = textKey(k)
		case deployment.GroupByDesiredState:
			out.DesiredState = textKey(k)
		case deployment.GroupByStrategy:
			out.Strategy = textKey(k)
		case deployment.GroupByCreatedAt:
			if k.Time == nil {
				out.CreatedAt = patch.Null[string]()
			} else {
				out.CreatedAt = patch.Set(k.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
			}
		}
	}
	return out
}

func textKey(k query.GroupKey) patch.Value[string] {
	if k.Text == nil {
		return patch.Null[string]()
	}
	return patch.Set(*k.Text)
}
