package containerregistrynamespacesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// AdminAggregateContainerRegistryNamespaces computes the namespaces in total and for each
// group.
func (h *Handler) AdminAggregateContainerRegistryNamespaces(ctx context.Context, req gen.AdminAggregateContainerRegistryNamespacesRequestObject) (gen.AdminAggregateContainerRegistryNamespacesResponseObject, error) {
	in := registrynamespace.AggregateInput{}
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
	return gen.AdminAggregateContainerRegistryNamespaces200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order registry_id,
// is_global, state.
func aggregateGroups(g *gen.ContainerRegistryNamespaceGroupBy) ([]query.Group[registrynamespace.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[registrynamespace.GroupField]
	if g.RegistryId != nil {
		out = append(out, query.Group[registrynamespace.GroupField]{Field: registrynamespace.GroupRegistryID})
	}
	if g.IsGlobal != nil {
		out = append(out, query.Group[registrynamespace.GroupField]{Field: registrynamespace.GroupIsGlobal})
	}
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, registryapi.NamespaceInvalidFilter(registryapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[registrynamespace.GroupField]{Field: registrynamespace.GroupState})
	}
	return out, nil
}

func aggregateOrders(keys []gen.ContainerRegistryNamespaceAggregateOrderBy) ([]query.Order[registrynamespace.AggregatePart], error) {
	out := make([]query.Order[registrynamespace.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part registrynamespace.AggregatePart
			dir  *gen.OrderDirection
		}{
			{registrynamespace.PartRegistryID, k.RegistryId}, {registrynamespace.PartIsGlobal, k.IsGlobal}, {registrynamespace.PartState, k.State}, {registrynamespace.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(registryapi.NamespaceInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[registrynamespace.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[registrynamespace.GroupField], res query.AggregateResult) gen.ContainerRegistryNamespaceAggregate {
	out := gen.ContainerRegistryNamespaceAggregate{
		Total:  gen.ContainerRegistryNamespaceAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ContainerRegistryNamespaceAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ContainerRegistryNamespaceAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[registrynamespace.GroupField], keys []query.GroupKey) gen.ContainerRegistryNamespaceGroupKey {
	var out gen.ContainerRegistryNamespaceGroupKey
	for i, g := range groups {
		switch g.Field {
		case registrynamespace.GroupRegistryID:
			out.RegistryId = uuidKey(keys[i])
		case registrynamespace.GroupIsGlobal:
			out.IsGlobal = patch.Null[bool]()
			if keys[i].Bool != nil {
				out.IsGlobal = patch.Set(*keys[i].Bool)
			}
		case registrynamespace.GroupState:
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

func uuidKey(k query.GroupKey) patch.Value[string] {
	if k.UUID == nil {
		return patch.Null[string]()
	}
	return patch.Set(k.UUID.String())
}
