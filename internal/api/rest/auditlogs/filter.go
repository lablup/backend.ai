package auditlogsrest

import (
	"github.com/lablup/backend.ai/internal/api/auditlogapi"
	"github.com/lablup/backend.ai/internal/api/rest/auditlogs/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
)

func globalFilter(f gen.AdminAuditLogFilter) (auditlog.Filter, error) {
	out, err := baseFilter(gen.AuditLogFilter{
		ActedAs: f.ActedAs, ActionId: f.ActionId, ActionKind: f.ActionKind, ActionName: f.ActionName, CreatedAt: f.CreatedAt,
		EntityId: f.EntityId, EntityType: f.EntityType, Operation: f.Operation, RequestId: f.RequestId,
		Status: f.Status, TriggeredBy: f.TriggeredBy,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, globalFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, globalFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, globalFilter)
	return out, err
}

func scopedFilter(f gen.ScopedAuditLogFilter) (auditlog.Filter, error) {
	out, err := baseFilter(gen.AuditLogFilter{
		ActedAs: f.ActedAs, ActionId: f.ActionId, ActionKind: f.ActionKind, ActionName: f.ActionName, CreatedAt: f.CreatedAt,
		EntityId: f.EntityId, EntityType: f.EntityType, Operation: f.Operation, RequestId: f.RequestId,
		Status: f.Status, TriggeredBy: f.TriggeredBy,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

// nested converts the list of a nested filter; a nil list is nil.
func nested[F any](list *[]F, convert func(F) (auditlog.Filter, error)) ([]auditlog.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]auditlog.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.AuditLogFilter) (auditlog.Filter, error) {
	var out auditlog.Filter
	var err error
	out.EntityType = restfilter.String((*restfilter.StringInput)(f.EntityType))
	out.ActionName = restfilter.String((*restfilter.StringInput)(f.ActionName))
	out.RequestID = restfilter.String((*restfilter.StringInput)(f.RequestId))
	out.EntityID, out.ActionID = restfilter.UUID((*restfilter.UUIDInput)(f.EntityId)), restfilter.UUID((*restfilter.UUIDInput)(f.ActionId))
	out.TriggeredBy, out.ActedAs = restfilter.UUID((*restfilter.UUIDInput)(f.TriggeredBy)), restfilter.UUID((*restfilter.UUIDInput)(f.ActedAs))
	if out.ActionKind, err = restfilter.EnumFilter[gen.AuditLogActionKind, auditlog.ActionKind](auditlogapi.InvalidFilter, (*restfilter.EnumInput[gen.AuditLogActionKind])(f.ActionKind)); err != nil {
		return out, err
	}
	if out.Operation, err = restfilter.EnumFilter[gen.AuditLogOperation, auditlog.Operation](auditlogapi.InvalidFilter, (*restfilter.EnumInput[gen.AuditLogOperation])(f.Operation)); err != nil {
		return out, err
	}
	if out.Status, err = restfilter.EnumFilter[gen.AuditLogStatus, auditlog.Status](auditlogapi.InvalidFilter, (*restfilter.EnumInput[gen.AuditLogStatus])(f.Status)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	return out, nil
}
