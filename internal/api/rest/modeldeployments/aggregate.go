package modeldeploymentsrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateModelDeployments counts the model deployments in total and for each group.
func (h *Handler) AdminAggregateModelDeployments(ctx context.Context, req gen.AdminAggregateModelDeploymentsRequestObject) (gen.AdminAggregateModelDeploymentsResponseObject, error) {
	var in deployment.ModelAggregateInput
	if b := req.Body; b != nil {
		var err error
		if in, err = aggregateInput(b.Filter, b.GroupBy, b.OrderBy, b.Limit); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregateModels(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateModelDeployments200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// ScopedAggregateModelDeployments counts the model deployments of each scope named. A scope
// the caller may not read has an error and no values.
func (h *Handler) ScopedAggregateModelDeployments(ctx context.Context, req gen.ScopedAggregateModelDeploymentsRequestObject) (gen.ScopedAggregateModelDeploymentsResponseObject, error) {
	b := req.Body
	in, err := aggregateInput(adminOf(b.Filter), b.GroupBy, b.OrderBy, b.Limit)
	if err != nil {
		return nil, err
	}
	scopes := make([]deployment.Scope, len(b.Scope))
	for i, s := range b.Scope {
		scopes[i] = aggregateScope(s)
	}
	res, err := h.ops.ScopedAggregateModels(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	out := gen.ScopedModelDeploymentAggregateList{Items: make([]gen.ScopedModelDeploymentAggregate, len(res))}
	for i, r := range res {
		item := gen.ScopedModelDeploymentAggregate{
			Scope:  gen.ModelDeploymentAggregateScope{DomainId: first(r.Scope.Domains), ProjectId: first(r.Scope.Projects), UserId: first(r.Scope.Users)},
			Groups: []gen.ModelDeploymentAggregateGroup{},
		}
		if r.Err != nil {
			msg := deploymentapi.FailureMessage(r.Err)
			item.Error = &msg
		} else {
			agg := aggregateResult(in.GroupBy, r.Result)
			item.Total, item.Groups = &agg.Total, agg.Groups
		}
		out.Items[i] = item
	}
	return gen.ScopedAggregateModelDeployments200JSONResponse(out), nil
}

func aggregateInput(f *gen.AdminModelDeploymentFilter, g *gen.ModelDeploymentGroupBy, o *[]gen.ModelDeploymentAggregateOrderBy, limit *int) (deployment.ModelAggregateInput, error) {
	in := deployment.ModelAggregateInput{Limit: limit}
	var err error
	if f != nil {
		if in.Filter, err = modelFilter(*f); err != nil {
			return in, err
		}
	}
	if in.GroupBy, err = aggregateGroups(g); err != nil {
		return in, err
	}
	if o != nil {
		in.Order, err = aggregateOrders(*o)
	}
	return in, err
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.ModelDeploymentGroupBy) ([]query.Group[deployment.GroupField], error) {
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

func aggregateOrders(keys []gen.ModelDeploymentAggregateOrderBy) ([]query.Order[deployment.AggregatePart], error) {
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

func aggregateResult(groups []query.Group[deployment.GroupField], res query.AggregateResult) gen.ModelDeploymentAggregate {
	out := gen.ModelDeploymentAggregate{
		Total:  gen.ModelDeploymentAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ModelDeploymentAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ModelDeploymentAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[deployment.GroupField], keys []query.GroupKey) gen.ModelDeploymentGroupKey {
	var out gen.ModelDeploymentGroupKey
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

func first[K entity.Kind](ids []entity.ID[K]) *openapi_types.UUID {
	if len(ids) == 0 {
		return nil
	}
	id := ids[0].UUID()
	return &id
}

func scopeOf(s gen.ModelDeploymentScope) deployment.Scope {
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

func aggregateScope(s gen.ModelDeploymentAggregateScopeInput) deployment.Scope {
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
