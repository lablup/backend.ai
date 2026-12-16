package rolesrest

import (
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/roles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/roleapi"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/role"
)

func aggregateGroups(g *gen.RoleGroupBy) ([]query.Group[role.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[role.GroupField]
	if g.ScopeType != nil {
		out = append(out, query.Group[role.GroupField]{Field: role.GroupScopeType})
	}
	for _, e := range []struct {
		field role.GroupField
		group *gen.EnumGroup
	}{{role.GroupSource, g.Source}, {role.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, roleapi.InvalidFilter("includeEmpty of a group is not supported")
		}
		out = append(out, query.Group[role.GroupField]{Field: e.field})
	}
	if g.RolePresetId != nil {
		out = append(out, query.Group[role.GroupField]{Field: role.GroupRolePreset})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[role.GroupField]{Field: role.GroupCreatedAt, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.RoleAggregateOrderBy) ([]query.Order[role.AggregatePart], error) {
	out := make([]query.Order[role.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part role.AggregatePart
			dir  *gen.OrderDirection
		}{
			{role.PartScopeType, k.ScopeType}, {role.PartSource, k.Source}, {role.PartState, k.State},
			{role.PartRolePreset, k.RolePresetId}, {role.PartCreatedAt, k.CreatedAt}, {role.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(roleapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[role.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[role.GroupField], res query.AggregateResult) gen.RoleAggregate {
	out := gen.RoleAggregate{Total: gen.RoleAggregateValues{Count: res.Total.Count}, Groups: make([]gen.RoleAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.RoleAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[role.GroupField], keys []query.GroupKey) gen.RoleGroupKey {
	var out gen.RoleGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case role.GroupScopeType:
			out.ScopeType = textKey(k)
		case role.GroupSource:
			out.Source = textKey(k)
		case role.GroupState:
			out.State = textKey(k)
		case role.GroupRolePreset:
			out.RolePresetId = patch.Null[string]()
			if k.UUID != nil {
				out.RolePresetId = patch.Set(k.UUID.String())
			}
		case role.GroupCreatedAt:
			out.CreatedAt = patch.Null[string]()
			if k.Time != nil {
				out.CreatedAt = patch.Set(k.Time.UTC().Format(time.RFC3339Nano))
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
