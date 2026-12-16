package projectsrest

import (
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func aggregateGroups(g *gen.ProjectGroupBy) ([]query.Group[project.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[project.GroupField]
	if g.DomainId != nil {
		out = append(out, query.Group[project.GroupField]{Field: project.GroupDomain})
	}
	for _, e := range []struct {
		field project.GroupField
		group *gen.EnumGroup
	}{{project.GroupType, g.Type}, {project.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, projectapi.InvalidFilter("includeEmpty of a group is not supported")
		}
		out = append(out, query.Group[project.GroupField]{Field: e.field})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[project.GroupField]{Field: project.GroupCreatedAt, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.ProjectAggregateOrderBy) ([]query.Order[project.AggregatePart], error) {
	out := make([]query.Order[project.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part project.AggregatePart
			dir  *gen.OrderDirection
		}{
			{project.PartDomain, k.DomainId}, {project.PartType, k.Type}, {project.PartState, k.State},
			{project.PartCreatedAt, k.CreatedAt}, {project.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(projectapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[project.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[project.GroupField], res query.AggregateResult) gen.ProjectAggregate {
	out := gen.ProjectAggregate{Total: gen.ProjectAggregateValues{Count: res.Total.Count}, Groups: make([]gen.ProjectAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ProjectAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null. The type is named as the
// enum of the API names it (model_store).
func groupKey(groups []query.Group[project.GroupField], keys []query.GroupKey) gen.ProjectGroupKey {
	var out gen.ProjectGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case project.GroupDomain:
			out.DomainId = patch.Null[string]()
			if k.UUID != nil {
				out.DomainId = patch.Set(k.UUID.String())
			}
		case project.GroupType:
			out.Type = patch.Null[string]()
			if k.Text != nil {
				out.Type = patch.Set(strings.ReplaceAll(*k.Text, "-", "_"))
			}
		case project.GroupState:
			out.State = patch.Null[string]()
			if k.Text != nil {
				out.State = patch.Set(*k.Text)
			}
		case project.GroupCreatedAt:
			out.CreatedAt = patch.Null[string]()
			if k.Time != nil {
				out.CreatedAt = patch.Set(k.Time.UTC().Format(time.RFC3339Nano))
			}
		}
	}
	return out
}
