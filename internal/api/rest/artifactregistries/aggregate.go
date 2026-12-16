package artifactregistriesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifactregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateArtifactRegistries computes the artifact registries in total and for each group.
func (h *Handler) AdminAggregateArtifactRegistries(ctx context.Context, req gen.AdminAggregateArtifactRegistriesRequestObject) (gen.AdminAggregateArtifactRegistriesResponseObject, error) {
	in := artifactregistry.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
		if g := b.GroupBy; g != nil && g.Type != nil {
			in.GroupBy = []query.Group[artifactregistry.GroupField]{{Field: artifactregistry.GroupType}}
		}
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
	return gen.AdminAggregateArtifactRegistries200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

func aggregateOrders(keys []gen.ArtifactRegistryAggregateOrderBy) ([]query.Order[artifactregistry.AggregatePart], error) {
	out := make([]query.Order[artifactregistry.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifactregistry.AggregatePart
			dir  *gen.OrderDirection
		}{
			{artifactregistry.PartType, k.Type}, {artifactregistry.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactapi.RegistryInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifactregistry.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[artifactregistry.GroupField], res query.AggregateResult) gen.ArtifactRegistryAggregate {
	out := gen.ArtifactRegistryAggregate{
		Total:  gen.ArtifactRegistryAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ArtifactRegistryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		var key gen.ArtifactRegistryGroupKey
		for i, f := range groups {
			if f.Field == artifactregistry.GroupType {
				key.Type = textKey(g.Keys[i])
			}
		}
		out.Groups = append(out.Groups, gen.ArtifactRegistryAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func textKey(k query.GroupKey) patch.Value[string] {
	if k.Text == nil {
		return patch.Null[string]()
	}
	return patch.Set(*k.Text)
}
