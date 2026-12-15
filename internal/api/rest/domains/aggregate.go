package domainsrest

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateDomains computes the values of the domains in total and for each group.
func (h *Handler) AdminAggregateDomains(ctx context.Context, req gen.AdminAggregateDomainsRequestObject) (gen.AdminAggregateDomainsResponseObject, error) {
	in := domain.AggregateInput{}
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
	return gen.AdminAggregateDomains200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.DomainGroupBy) ([]query.Group[domain.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[domain.GroupField]
	for _, e := range []struct {
		field domain.GroupField
		group *gen.EnumGroup
	}{{domain.GroupState, g.State}, {domain.GroupDesiredState, g.DesiredState}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, domainapi.InvalidFilter(domainapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[domain.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field domain.GroupField
		group *gen.DateTimeGroup
	}{{domain.GroupCreatedAt, g.CreatedAt}, {domain.GroupUpdatedAt, g.UpdatedAt}} {
		if e.group == nil {
			continue
		}
		interval, tz := aggregateInterval(e.group.Interval), e.group.Timezone
		out = append(out, query.Group[domain.GroupField]{Field: e.field, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.DomainAggregateOrderBy) ([]query.Order[domain.AggregatePart], error) {
	out := make([]query.Order[domain.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part domain.AggregatePart
			dir  *gen.OrderDirection
		}{
			{domain.PartState, k.State}, {domain.PartDesiredState, k.DesiredState},
			{domain.PartCreatedAt, k.CreatedAt}, {domain.PartUpdatedAt, k.UpdatedAt}, {domain.PartCount, k.Count},
			{domain.PartCreatedAtMin, k.CreatedAtMin}, {domain.PartCreatedAtMax, k.CreatedAtMax},
			{domain.PartUpdatedAtMin, k.UpdatedAtMin}, {domain.PartUpdatedAtMax, k.UpdatedAtMax},
			{domain.PartIsDefaultTrueCount, k.IsDefaultTrueCount}, {domain.PartIsDefaultFalseCount, k.IsDefaultFalseCount},
		} {
			if e.dir != nil {
				d, err := restfilter.Direction(domainapi.InvalidFilter, *e.dir)
				if err != nil {
					return nil, err
				}
				out = append(out, query.Order[domain.AggregatePart]{Field: e.part, Direction: d})
			}
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[domain.GroupField], res query.AggregateResult) gen.DomainAggregate {
	total := res.Total
	out := gen.DomainAggregate{
		Total: gen.DomainAggregateValues{
			Count:     total.Count,
			CreatedAt: dateTimeValue(total.Times[domain.MeasureCreatedAt]),
			UpdatedAt: dateTimeValue(total.Times[domain.MeasureUpdatedAt]),
			IsDefault: boolValue(total.Bools[0]),
		},
		Groups: make([]gen.DomainAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.DomainAggregateGroup{
			Key:       groupKey(groups, g.Keys),
			Count:     g.Values.Count,
			CreatedAt: dateTimeValue(g.Values.Times[domain.MeasureCreatedAt]),
			UpdatedAt: dateTimeValue(g.Values.Times[domain.MeasureUpdatedAt]),
			IsDefault: boolValue(g.Values.Bools[0]),
		})
	}
	return out
}

func dateTimeValue(v query.TimeValue) gen.AggregateDateTime {
	return gen.AggregateDateTime{Count: v.Count, Min: v.Min, Max: v.Max}
}

func boolValue(v query.BoolValue) gen.AggregateBoolean {
	return gen.AggregateBoolean{Count: v.Count, TrueCount: v.TrueCount, FalseCount: v.FalseCount}
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[domain.GroupField], keys []query.GroupKey) gen.DomainGroupKey {
	var out gen.DomainGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case domain.GroupState:
			out.State = textKey(k)
		case domain.GroupDesiredState:
			out.DesiredState = textKey(k)
		case domain.GroupCreatedAt:
			out.CreatedAt = timeKey(k)
		case domain.GroupUpdatedAt:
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
