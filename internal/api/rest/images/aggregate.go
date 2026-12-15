package imagesrest

import (
	"context"
	"strings"

	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/rest/images/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateImages counts the images in total and for each group.
func (h *Handler) AdminAggregateImages(ctx context.Context, req gen.AdminAggregateImagesRequestObject) (gen.AdminAggregateImagesResponseObject, error) {
	in := image.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := adminFilter(*b.Filter)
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
	return gen.AdminAggregateImages200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.ImageGroupBy) ([]query.Group[image.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[image.GroupField]
	for _, e := range []struct {
		field image.GroupField
		group *gen.EnumGroup
	}{{image.GroupType, g.Type}, {image.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, imageapi.InvalidFilter(imageapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[image.GroupField]{Field: e.field})
	}
	if g.Architecture != nil {
		out = append(out, query.Group[image.GroupField]{Field: image.GroupArchitecture})
	}
	if g.NamespaceId != nil {
		out = append(out, query.Group[image.GroupField]{Field: image.GroupNamespaceID})
	}
	return sortGroups(out), nil
}

// sortGroups puts the groups in the fixed order: type, architecture, namespace_id, state.
func sortGroups(in []query.Group[image.GroupField]) []query.Group[image.GroupField] {
	out := make([]query.Group[image.GroupField], 0, len(in))
	for _, f := range []image.GroupField{image.GroupType, image.GroupArchitecture, image.GroupNamespaceID, image.GroupState} {
		for _, g := range in {
			if g.Field == f {
				out = append(out, g)
			}
		}
	}
	return out
}

func aggregateOrders(keys []gen.ImageAggregateOrderBy) ([]query.Order[image.AggregatePart], error) {
	out := make([]query.Order[image.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part image.AggregatePart
			dir  *gen.OrderDirection
		}{
			{image.PartType, k.Type}, {image.PartArchitecture, k.Architecture}, {image.PartNamespaceID, k.NamespaceId},
			{image.PartState, k.State}, {image.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(imageapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[image.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[image.GroupField], res query.AggregateResult) gen.ImageAggregate {
	out := gen.ImageAggregate{
		Total:  gen.ImageAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ImageAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ImageAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[image.GroupField], keys []query.GroupKey) gen.ImageGroupKey {
	var out gen.ImageGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case image.GroupType:
			out.Type = lowerKey(textKey(k))
		case image.GroupArchitecture:
			out.Architecture = textKey(k)
		case image.GroupNamespaceID:
			out.NamespaceId = idKey(k)
		case image.GroupState:
			out.State = textKey(k)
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

// lowerKey lowers the text of a key: the column stores the type in upper case and the REST
// value is lower case.
func lowerKey(v patch.Value[string]) patch.Value[string] {
	if s, ok := v.Get(); ok {
		return patch.Set(strings.ToLower(s))
	}
	return v
}
