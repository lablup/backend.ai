package usersrest

import (
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
)

func aggregateGroups(g *gen.UserGroupBy) ([]query.Group[user.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[user.GroupField]
	if g.DomainId != nil {
		out = append(out, query.Group[user.GroupField]{Field: user.GroupDomain})
	}
	for _, e := range []struct {
		field user.GroupField
		group *gen.EnumGroup
	}{{user.GroupRole, g.Role}, {user.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, userapi.InvalidFilter("includeEmpty of a group is not supported")
		}
		out = append(out, query.Group[user.GroupField]{Field: e.field})
	}
	if g.IsActive != nil {
		out = append(out, query.Group[user.GroupField]{Field: user.GroupIsActive})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[user.GroupField]{Field: user.GroupCreatedAt, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.UserAggregateOrderBy) ([]query.Order[user.AggregatePart], error) {
	out := make([]query.Order[user.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part user.AggregatePart
			dir  *gen.OrderDirection
		}{
			{user.PartDomain, k.DomainId}, {user.PartRole, k.Role}, {user.PartState, k.State},
			{user.PartIsActive, k.IsActive}, {user.PartCreatedAt, k.CreatedAt}, {user.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(userapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[user.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[user.GroupField], res query.AggregateResult) gen.UserAggregate {
	out := gen.UserAggregate{Total: gen.UserAggregateValues{Count: res.Total.Count}, Groups: make([]gen.UserAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.UserAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[user.GroupField], keys []query.GroupKey) gen.UserGroupKey {
	var out gen.UserGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case user.GroupDomain:
			out.DomainId = patch.Null[string]()
			if k.UUID != nil {
				out.DomainId = patch.Set(k.UUID.String())
			}
		case user.GroupRole:
			out.Role = textKey(k)
		case user.GroupState:
			out.State = textKey(k)
		case user.GroupIsActive:
			out.IsActive = patch.Null[bool]()
			if k.Bool != nil {
				out.IsActive = patch.Set(*k.Bool)
			}
		case user.GroupCreatedAt:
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
