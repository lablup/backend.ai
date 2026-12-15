package auditlogsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/auditlogapi"
	"github.com/lablup/backend.ai/internal/api/rest/auditlogs/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminAggregateAuditLogs counts the records in total and for each group.
func (h *Handler) AdminAggregateAuditLogs(ctx context.Context, req gen.AdminAggregateAuditLogsRequestObject) (gen.AdminAggregateAuditLogsResponseObject, error) {
	b := req.Body
	in := auditlog.AggregateInput{Limit: b.Limit}
	f, err := globalFilter(*b.Filter)
	if err != nil {
		return nil, err
	}
	in.Filter = f
	if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
		return nil, err
	}
	if b.OrderBy != nil {
		if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateAuditLogs200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// aggregateGroups returns the group fields a request sets, in the fixed order of the fields.
func aggregateGroups(g *gen.AuditLogGroupBy) ([]auditlog.Group, error) {
	if g == nil {
		return nil, nil
	}
	var out []auditlog.Group
	for _, e := range []struct {
		field       auditlog.GroupField
		set         bool
		includeNull *bool
		enum        *gen.EnumGroup
	}{
		{field: auditlog.GroupEntityType, set: g.EntityType != nil, includeNull: includeNullOf(g.EntityType)},
		{field: auditlog.GroupOperation, set: g.Operation != nil, enum: g.Operation},
		{field: auditlog.GroupStatus, set: g.Status != nil, enum: g.Status},
		{field: auditlog.GroupActionName, set: g.ActionName != nil, includeNull: includeNullOf(g.ActionName)},
		{field: auditlog.GroupTriggeredBy, set: g.TriggeredBy != nil, includeNull: includeNullOfUser(g.TriggeredBy)},
	} {
		if !e.set {
			continue
		}
		if e.enum != nil && e.enum.IncludeEmpty != nil && *e.enum.IncludeEmpty {
			return nil, auditlogapi.InvalidFilter("includeEmpty is not supported")
		}
		out = append(out, auditlog.Group{Field: e.field, WithoutNull: e.includeNull != nil && !*e.includeNull})
	}
	return out, nil
}

func includeNullOf(g *gen.StringGroup) *bool {
	if g == nil {
		return nil
	}
	return g.IncludeNull
}

func includeNullOfUser(g *gen.UUIDGroup) *bool {
	if g == nil {
		return nil
	}
	return g.IncludeNull
}

func aggregateOrders(keys []gen.AuditLogAggregateOrderBy) ([]query.Order[auditlog.AggregatePart], error) {
	out := make([]query.Order[auditlog.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part auditlog.AggregatePart
			dir  *gen.OrderDirection
		}{
			{auditlog.PartEntityType, k.EntityType}, {auditlog.PartOperation, k.Operation}, {auditlog.PartStatus, k.Status},
			{auditlog.PartActionName, k.ActionName}, {auditlog.PartTriggeredBy, k.TriggeredBy}, {auditlog.PartCount, k.Count},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(auditlogapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[auditlog.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []auditlog.Group, res query.AggregateResult) gen.AuditLogAggregate {
	out := gen.AuditLogAggregate{
		Total:  gen.AuditLogAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.AuditLogAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.AuditLogAggregateGroup{Key: groupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request
// is left out of the response, and a field with no value is null.
func groupKey(groups []auditlog.Group, keys []query.GroupKey) gen.AuditLogGroupKey {
	var out gen.AuditLogGroupKey
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case auditlog.GroupEntityType:
			out.EntityType = textKey(k)
		case auditlog.GroupOperation:
			out.Operation = textKey(k)
		case auditlog.GroupStatus:
			out.Status = textKey(k)
		case auditlog.GroupActionName:
			out.ActionName = textKey(k)
		case auditlog.GroupTriggeredBy:
			out.TriggeredBy = uuidKey(k)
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
