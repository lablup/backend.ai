package artifactsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifacts/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateArtifacts computes the artifacts in total and for each group.
func (h *Handler) AdminAggregateArtifacts(ctx context.Context, req gen.AdminAggregateArtifactsRequestObject) (gen.AdminAggregateArtifactsResponseObject, error) {
	in := artifact.AggregateInput{}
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
	return gen.AdminAggregateArtifacts200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order type, state,
// registry_id.
func aggregateGroups(g *gen.ArtifactGroupBy) ([]query.Group[artifact.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[artifact.GroupField]
	for _, e := range []struct {
		set          bool
		includeEmpty *bool
		field        artifact.GroupField
	}{
		{g.Type != nil, includeEmpty(g.Type), artifact.GroupType},
		{g.State != nil, includeEmpty(g.State), artifact.GroupState},
		{g.RegistryId != nil, nil, artifact.GroupRegistryID},
	} {
		if !e.set {
			continue
		}
		if e.includeEmpty != nil && *e.includeEmpty {
			return nil, artifactapi.ArtifactInvalidFilter(artifactapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[artifact.GroupField]{Field: e.field})
	}
	return out, nil
}

func includeEmpty(g *gen.EnumGroup) *bool {
	if g == nil {
		return nil
	}
	return g.IncludeEmpty
}

func aggregateOrders(keys []gen.ArtifactAggregateOrderBy) ([]query.Order[artifact.AggregatePart], error) {
	out := make([]query.Order[artifact.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifact.AggregatePart
			dir  *gen.OrderDirection
		}{
			{artifact.PartType, k.Type}, {artifact.PartState, k.State}, {artifact.PartRegistryID, k.RegistryId}, {artifact.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactapi.ArtifactInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifact.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[artifact.GroupField], res query.AggregateResult) gen.ArtifactAggregate {
	out := gen.ArtifactAggregate{
		Total:  gen.ArtifactAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ArtifactAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ArtifactAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[artifact.GroupField], keys []query.GroupKey) gen.ArtifactGroupKey {
	var out gen.ArtifactGroupKey
	for i, g := range groups {
		switch g.Field {
		case artifact.GroupType:
			out.Type = textKey(keys[i])
		case artifact.GroupState:
			out.State = textKey(keys[i])
		case artifact.GroupRegistryID:
			out.RegistryId = idKey(keys[i])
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

func idKey(k query.GroupKey) patch.Value[string] {
	if k.UUID == nil {
		return patch.Null[string]()
	}
	return patch.Set(k.UUID.String())
}
