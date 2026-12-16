package artifactstoragesrest

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/api/artifactstorageapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifactstorages/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateArtifactStorages computes the artifact storages in total and for each group.
func (h *Handler) AdminAggregateArtifactStorages(ctx context.Context, req gen.AdminAggregateArtifactStoragesRequestObject) (gen.AdminAggregateArtifactStoragesResponseObject, error) {
	in := artifactstorage.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
		in.GroupBy = aggregateGroups(b.GroupBy)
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
	return gen.AdminAggregateArtifactStorages200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order type,
// created_at, updated_at.
func aggregateGroups(g *gen.ArtifactStorageGroupBy) []query.Group[artifactstorage.GroupField] {
	if g == nil {
		return nil
	}
	var out []query.Group[artifactstorage.GroupField]
	if g.Type != nil {
		out = append(out, query.Group[artifactstorage.GroupField]{Field: artifactstorage.GroupType})
	}
	for _, e := range []struct {
		field artifactstorage.GroupField
		group *gen.DateTimeGroup
	}{{artifactstorage.GroupCreatedAt, g.CreatedAt}, {artifactstorage.GroupUpdatedAt, g.UpdatedAt}} {
		if e.group == nil {
			continue
		}
		interval, tz := interval(e.group.Interval), e.group.Timezone
		out = append(out, query.Group[artifactstorage.GroupField]{Field: e.field, Interval: &interval, Timezone: &tz})
	}
	return out
}

func interval(i gen.AggregateInterval) query.Interval {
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

func aggregateOrders(keys []gen.ArtifactStorageAggregateOrderBy) ([]query.Order[artifactstorage.AggregatePart], error) {
	out := make([]query.Order[artifactstorage.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifactstorage.AggregatePart
			dir  *gen.OrderDirection
		}{
			{artifactstorage.PartType, k.Type}, {artifactstorage.PartCreatedAt, k.CreatedAt},
			{artifactstorage.PartUpdatedAt, k.UpdatedAt}, {artifactstorage.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactstorageapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifactstorage.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[artifactstorage.GroupField], res query.AggregateResult) gen.ArtifactStorageAggregate {
	out := gen.ArtifactStorageAggregate{
		Total:  gen.ArtifactStorageAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ArtifactStorageAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ArtifactStorageAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[artifactstorage.GroupField], keys []query.GroupKey) gen.ArtifactStorageGroupKey {
	var out gen.ArtifactStorageGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case artifactstorage.GroupType:
			out.Type = textKey(k)
		case artifactstorage.GroupCreatedAt:
			out.CreatedAt = timeKey(k)
		case artifactstorage.GroupUpdatedAt:
			out.UpdatedAt = timeKey(k)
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

func timeKey(k query.GroupKey) patch.Value[string] {
	if k.Time == nil {
		return patch.Null[string]()
	}
	return patch.Set(k.Time.UTC().Format(time.RFC3339Nano))
}
