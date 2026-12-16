package storagevolumesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/storagevolumes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagevolumeapi"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// AdminAggregateStorageVolumes computes the storage volumes in total and for each group.
func (h *Handler) AdminAggregateStorageVolumes(ctx context.Context, req gen.AdminAggregateStorageVolumesRequestObject) (gen.AdminAggregateStorageVolumesResponseObject, error) {
	var in storagevolume.AggregateInput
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
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateStorageVolumes200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order state,
// storage_backend_id.
func aggregateGroups(g *gen.StorageVolumeGroupBy) ([]storagevolume.Group, error) {
	if g == nil {
		return nil, nil
	}
	var out []storagevolume.Group
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, storagevolumeapi.InvalidFilter(storagevolumeapi.UnsupportedIncludeEmpty)
		}
		out = append(out, storagevolume.Group{Field: storagevolume.GroupState})
	}
	if g.StorageBackendId != nil {
		out = append(out, storagevolume.Group{
			Field:       storagevolume.GroupStorageBackendID,
			WithoutNull: g.StorageBackendId.IncludeNull != nil && !*g.StorageBackendId.IncludeNull,
		})
	}
	return out, nil
}

func aggregateOrders(keys []gen.StorageVolumeAggregateOrderBy) ([]query.Order[storagevolume.AggregatePart], error) {
	out := make([]query.Order[storagevolume.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part storagevolume.AggregatePart
			dir  *gen.OrderDirection
		}{
			{storagevolume.PartState, k.State}, {storagevolume.PartStorageBackendID, k.StorageBackendId},
			{storagevolume.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(storagevolumeapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[storagevolume.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []storagevolume.Group, res query.AggregateResult) gen.StorageVolumeAggregate {
	out := gen.StorageVolumeAggregate{
		Total:  gen.StorageVolumeAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.StorageVolumeAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.StorageVolumeAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []storagevolume.Group, keys []query.GroupKey) gen.StorageVolumeGroupKey {
	var out gen.StorageVolumeGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case storagevolume.GroupState:
			out.State = textKey(k)
		case storagevolume.GroupStorageBackendID:
			out.StorageBackendId = uuidKey(k)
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
