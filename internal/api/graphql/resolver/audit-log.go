package resolver

import (
	"strings"

	"github.com/lablup/backend.ai/internal/api/auditlogapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func auditLogConnection(p auditlog.CursorPage, skip query.Skip) *gen.AuditLogConnection {
	out := &gen.AuditLogConnection{
		Edges:    make([]*gen.AuditLogEdge, 0, len(p.Items)),
		PageInfo: &gen.PageInfo{HasNextPage: p.HasNext},
	}
	for _, it := range p.Items {
		edge := &gen.AuditLogEdge{Cursor: it.Cursor}
		if !skip.Items {
			edge.Node = auditLogRecord(it.Record)
		}
		out.Edges = append(out.Edges, edge)
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

func auditLogPage(res query.Result[auditlog.Record]) *gen.AuditLogPage {
	out := &gen.AuditLogPage{Items: make([]*gen.AuditLog, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, auditLogRecord(r))
	}
	return out
}

func auditLogRecord(r auditlog.Record) *gen.AuditLog {
	out := &gen.AuditLog{
		ID:          r.ID.UUID(),
		ActionID:    r.ActionID,
		ActionName:  r.ActionName,
		Operation:   gen.AuditLogOperation(strings.ToUpper(string(r.Operation))),
		EntityType:  r.EntityType,
		EntityID:    r.EntityID,
		Status:      gen.AuditLogStatus(strings.ToUpper(string(r.Status))),
		Description: r.Description,
		TriggeredBy: r.TriggeredBy,
		ActedAs:     r.ActedAs,
		RequestID:   r.RequestID,
		ClientIP:    r.ClientIP,
		CreatedAt:   r.CreatedAt,
		Scopes:      make([]*gen.AuditLogScope, len(r.Scopes)),
	}
	if r.ActionKind != nil {
		k := gen.AuditLogActionKind(strings.ToUpper(string(*r.ActionKind)))
		out.ActionKind = &k
	}
	if r.Duration != nil {
		ms := float64(r.Duration.Microseconds()) / 1000
		out.DurationMs = &ms
	}
	for i, s := range r.Scopes {
		out.Scopes[i] = &gen.AuditLogScope{ScopeType: string(s.Type), ScopeID: s.ID}
	}
	return out
}

func auditLogTarget(t gen.AuditLogTargetInput) []auditlog.Target {
	if t.TriggeredByUserID != nil {
		u := entity.NewID[entity.UserKind](*t.TriggeredByUserID)
		return []auditlog.Target{{User: &u}}
	}
	e := entity.RuntimeID{Type: entity.Type(t.Entity.Type), UUID: t.Entity.ID}
	return []auditlog.Target{{Entity: &e}}
}

func globalAuditLogFilter(f gen.AdminAuditLogFilter) (auditlog.Filter, error) {
	out, err := baseAuditLogFilter(gen.AuditLogFilter{
		EntityType: f.EntityType, EntityID: f.EntityID, ActionID: f.ActionID, ActionKind: f.ActionKind, ActionName: f.ActionName,
		Operation: f.Operation, Status: f.Status, TriggeredBy: f.TriggeredBy, ActedAs: f.ActedAs, RequestID: f.RequestID, CreatedAt: f.CreatedAt,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedAuditLogFilters(f.And, globalAuditLogFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedAuditLogFilters(f.Or, globalAuditLogFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedAuditLogFilters(f.Not, globalAuditLogFilter)
	return out, err
}

func scopedAuditLogFilter(f gen.ScopedAuditLogFilter) (auditlog.Filter, error) {
	out, err := baseAuditLogFilter(gen.AuditLogFilter{
		EntityType: f.EntityType, EntityID: f.EntityID, ActionID: f.ActionID, ActionKind: f.ActionKind, ActionName: f.ActionName,
		Operation: f.Operation, Status: f.Status, TriggeredBy: f.TriggeredBy, ActedAs: f.ActedAs, RequestID: f.RequestID, CreatedAt: f.CreatedAt,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedAuditLogFilters(f.And, scopedAuditLogFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedAuditLogFilters(f.Or, scopedAuditLogFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedAuditLogFilters(f.Not, scopedAuditLogFilter)
	return out, err
}

func nestedAuditLogFilters[F any](list []*F, convert func(F) (auditlog.Filter, error)) ([]auditlog.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]auditlog.Filter, len(list))
	for i, f := range list {
		c, err := convert(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseAuditLogFilter(f gen.AuditLogFilter) (auditlog.Filter, error) {
	var out auditlog.Filter
	out.EntityType = stringFilter(f.EntityType)
	out.ActionName = stringFilter(f.ActionName)
	out.RequestID = stringFilter(f.RequestID)
	out.EntityID, out.ActionID = uuidFilter(f.EntityID), uuidFilter(f.ActionID)
	out.TriggeredBy, out.ActedAs = uuidFilter(f.TriggeredBy), uuidFilter(f.ActedAs)
	if k := f.ActionKind; k != nil {
		out.ActionKind = enumFilter[gen.AuditLogActionKind, auditlog.ActionKind](k.Equals, k.NotEquals, k.In, k.NotIn)
	}
	if o := f.Operation; o != nil {
		out.Operation = enumFilter[gen.AuditLogOperation, auditlog.Operation](o.Equals, o.NotEquals, o.In, o.NotIn)
	}
	if s := f.Status; s != nil {
		out.Status = enumFilter[gen.AuditLogStatus, auditlog.Status](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if t := f.CreatedAt; t != nil {
		out.CreatedAt = timeFilter(t)
	}
	return out, nil
}

// auditLogGroups returns the group fields a request sets, in the fixed order of the fields.
func auditLogGroups(g *gen.AuditLogGroupBy) ([]auditlog.Group, error) {
	if g == nil {
		return nil, nil
	}
	var out []auditlog.Group
	add := func(field auditlog.GroupField, includeNull *bool) {
		out = append(out, auditlog.Group{Field: field, WithoutNull: includeNull != nil && !*includeNull})
	}
	if g.EntityType != nil {
		add(auditlog.GroupEntityType, g.EntityType.IncludeNull)
	}
	for _, e := range []struct {
		field auditlog.GroupField
		group *gen.EnumGroup
	}{{auditlog.GroupOperation, g.Operation}, {auditlog.GroupStatus, g.Status}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, auditlogapi.InvalidFilter("includeEmpty is not supported")
		}
		add(e.field, nil)
	}
	if g.ActionName != nil {
		add(auditlog.GroupActionName, g.ActionName.IncludeNull)
	}
	if g.TriggeredBy != nil {
		add(auditlog.GroupTriggeredBy, g.TriggeredBy.IncludeNull)
	}
	return out, nil
}

func auditLogAggregateOrders(keys []*gen.AuditLogAggregateOrderBy) []query.Order[auditlog.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[auditlog.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part auditlog.AggregatePart
			dir  *gen.OrderDirection
		}{
			{auditlog.PartEntityType, k.EntityType}, {auditlog.PartOperation, k.Operation}, {auditlog.PartStatus, k.Status},
			{auditlog.PartActionName, k.ActionName}, {auditlog.PartTriggeredBy, k.TriggeredBy}, {auditlog.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[auditlog.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func auditLogAggregate(groups []auditlog.Group, res query.AggregateResult) *gen.AuditLogAggregate {
	out := &gen.AuditLogAggregate{
		Total:  &gen.AuditLogAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.AuditLogAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.AuditLogAggregateGroup{Key: auditLogGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

func auditLogGroupKey(groups []auditlog.Group, keys []query.GroupKey) *gen.AuditLogGroupKey {
	out := &gen.AuditLogGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case auditlog.GroupEntityType:
			out.EntityType = k.Text
		case auditlog.GroupOperation:
			if k.Text != nil {
				v := gen.AuditLogOperation(strings.ToUpper(*k.Text))
				out.Operation = &v
			}
		case auditlog.GroupStatus:
			if k.Text != nil {
				v := gen.AuditLogStatus(strings.ToUpper(*k.Text))
				out.Status = &v
			}
		case auditlog.GroupActionName:
			out.ActionName = k.Text
		case auditlog.GroupTriggeredBy:
			out.TriggeredBy = k.UUID
		}
	}
	return out
}
