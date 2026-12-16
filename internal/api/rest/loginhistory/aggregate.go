package loginhistoryrest

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/api/loginhistoryapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginhistory/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateLoginHistories counts the rows in total and for each group.
func (h *Handler) AdminAggregateLoginHistories(ctx context.Context, req gen.AdminAggregateLoginHistoriesRequestObject) (gen.AdminAggregateLoginHistoriesResponseObject, error) {
	var in loginhistory.AggregateInput
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
			return nil, err
		}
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
	return gen.AdminAggregateLoginHistories200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.LoginHistoryGroupBy) ([]query.Group[loginhistory.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[loginhistory.GroupField]
	if g.Result != nil {
		if g.Result.IncludeEmpty != nil && *g.Result.IncludeEmpty {
			return nil, loginhistoryapi.InvalidFilter("includeEmpty is not supported")
		}
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupResult})
	}
	if g.DomainId != nil {
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupDomainID})
	}
	if g.UserId != nil {
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupUserID})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupCreatedAt, Interval: &interval, Timezone: &tz})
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

func aggregateOrders(keys []gen.LoginHistoryAggregateOrderBy) ([]query.Order[loginhistory.AggregatePart], error) {
	out := make([]query.Order[loginhistory.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part loginhistory.AggregatePart
			dir  *gen.OrderDirection
		}{
			{loginhistory.PartResult, k.Result}, {loginhistory.PartDomainID, k.DomainId},
			{loginhistory.PartUserID, k.UserId}, {loginhistory.PartCreatedAt, k.CreatedAt}, {loginhistory.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(loginhistoryapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[loginhistory.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[loginhistory.GroupField], res query.AggregateResult) gen.LoginHistoryAggregate {
	out := gen.LoginHistoryAggregate{
		Total:  gen.LoginHistoryAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.LoginHistoryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.LoginHistoryAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []query.Group[loginhistory.GroupField], keys []query.GroupKey) gen.LoginHistoryGroupKey {
	var out gen.LoginHistoryGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case loginhistory.GroupResult:
			out.Result = textKey(k)
		case loginhistory.GroupDomainID:
			out.DomainId = uuidKey(k)
		case loginhistory.GroupUserID:
			out.UserId = uuidKey(k)
		case loginhistory.GroupCreatedAt:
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
