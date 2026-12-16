package vfoldersrest

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// AdminAggregateVFolders counts the vfolders in total and for each group.
func (h *Handler) AdminAggregateVFolders(ctx context.Context, req gen.AdminAggregateVFoldersRequestObject) (gen.AdminAggregateVFoldersResponseObject, error) {
	in := vfolder.AggregateInput{}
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
	return gen.AdminAggregateVFolders200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.VFolderGroupBy) ([]query.Group[vfolder.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[vfolder.GroupField]
	for _, e := range []struct {
		field vfolder.GroupField
		group *gen.EnumGroup
	}{{vfolder.GroupState, g.State}, {vfolder.GroupDesiredState, g.DesiredState}, {vfolder.GroupUsageMode, g.UsageMode}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, vfolderapi.InvalidFilter(vfolderapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[vfolder.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field vfolder.GroupField
		group *gen.UUIDGroup
	}{{vfolder.GroupProjectID, g.ProjectId}, {vfolder.GroupStorageVolumeID, g.StorageVolumeId}} {
		if e.group != nil {
			out = append(out, query.Group[vfolder.GroupField]{Field: e.field})
		}
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[vfolder.GroupField]{Field: vfolder.GroupCreatedAt, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.VFolderAggregateOrderBy) ([]query.Order[vfolder.AggregatePart], error) {
	out := make([]query.Order[vfolder.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part vfolder.AggregatePart
			dir  *gen.OrderDirection
		}{
			{vfolder.PartState, k.State}, {vfolder.PartDesiredState, k.DesiredState}, {vfolder.PartUsageMode, k.UsageMode},
			{vfolder.PartProjectID, k.ProjectId}, {vfolder.PartStorageVolumeID, k.StorageVolumeId},
			{vfolder.PartCreatedAt, k.CreatedAt}, {vfolder.PartCount, k.Count},
		} {
			if e.dir != nil {
				d, err := restfilter.Direction(vfolderapi.InvalidFilter, *e.dir)
				if err != nil {
					return nil, err
				}
				out = append(out, query.Order[vfolder.AggregatePart]{Field: e.part, Direction: d})
			}
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[vfolder.GroupField], res query.AggregateResult) gen.VFolderAggregate {
	out := gen.VFolderAggregate{
		Total:  gen.VFolderAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.VFolderAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.VFolderAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[vfolder.GroupField], keys []query.GroupKey) gen.VFolderGroupKey {
	var out gen.VFolderGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case vfolder.GroupState:
			out.State = textKey(k)
		case vfolder.GroupDesiredState:
			out.DesiredState = textKey(k)
		case vfolder.GroupUsageMode:
			out.UsageMode = textKey(k)
		case vfolder.GroupProjectID:
			out.ProjectId = uuidKey(k)
		case vfolder.GroupStorageVolumeID:
			out.StorageVolumeId = uuidKey(k)
		case vfolder.GroupCreatedAt:
			out.CreatedAt = timeKey(k)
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

func timeKey(k query.GroupKey) patch.Value[string] {
	if k.Time == nil {
		return patch.Null[string]()
	}
	return patch.Set(k.Time.UTC().Format(time.RFC3339Nano))
}
