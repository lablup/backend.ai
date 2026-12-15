package containerregistriesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateContainerRegistries computes the container registry servers in total and for
// each group.
func (h *Handler) AdminAggregateContainerRegistries(ctx context.Context, req gen.AdminAggregateContainerRegistriesRequestObject) (gen.AdminAggregateContainerRegistriesResponseObject, error) {
	in := containerregistry.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
		groups, err := aggregateGroups(b.GroupBy)
		if err != nil {
			return nil, err
		}
		in.GroupBy = groups
		if b.OrderBy != nil {
			orders, err := aggregateOrders(*b.OrderBy)
			if err != nil {
				return nil, err
			}
			in.Order = orders
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateContainerRegistries200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order type, state.
func aggregateGroups(g *gen.ContainerRegistryGroupBy) ([]query.Group[containerregistry.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[containerregistry.GroupField]
	if g.Type != nil {
		out = append(out, query.Group[containerregistry.GroupField]{Field: containerregistry.GroupType})
	}
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, registryapi.InvalidFilter(registryapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[containerregistry.GroupField]{Field: containerregistry.GroupState})
	}
	return out, nil
}

func aggregateOrders(keys []gen.ContainerRegistryAggregateOrderBy) ([]query.Order[containerregistry.AggregatePart], error) {
	out := make([]query.Order[containerregistry.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part containerregistry.AggregatePart
			dir  *gen.OrderDirection
		}{
			{containerregistry.PartType, k.Type}, {containerregistry.PartState, k.State}, {containerregistry.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(registryapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[containerregistry.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[containerregistry.GroupField], res query.AggregateResult) gen.ContainerRegistryAggregate {
	out := gen.ContainerRegistryAggregate{
		Total:  gen.ContainerRegistryAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ContainerRegistryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ContainerRegistryAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[containerregistry.GroupField], keys []query.GroupKey) gen.ContainerRegistryGroupKey {
	var out gen.ContainerRegistryGroupKey
	for i, g := range groups {
		switch g.Field {
		case containerregistry.GroupType:
			out.Type = textKey(keys[i])
		case containerregistry.GroupState:
			out.State = textKey(keys[i])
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
