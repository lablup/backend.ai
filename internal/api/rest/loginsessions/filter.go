package loginsessionsrest

import (
	"github.com/lablup/backend.ai/internal/api/loginsessionapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginsessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
)

func globalFilter(f gen.AdminLoginSessionFilter) (loginsession.Filter, error) {
	out, err := baseFilter(gen.LoginSessionFilter{
		CreatedAt: f.CreatedAt, Id: f.Id, InvalidatedAt: f.InvalidatedAt, LastAccessedAt: f.LastAccessedAt,
		LoginClientTypeId: f.LoginClientTypeId, Status: f.Status, UserId: f.UserId,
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

func scopedFilter(f gen.ScopedLoginSessionFilter) (loginsession.Filter, error) {
	out, err := baseFilter(gen.LoginSessionFilter{
		CreatedAt: f.CreatedAt, Id: f.Id, InvalidatedAt: f.InvalidatedAt, LastAccessedAt: f.LastAccessedAt,
		LoginClientTypeId: f.LoginClientTypeId, Status: f.Status, UserId: f.UserId,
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
func nested[F any](list *[]F, convert func(F) (loginsession.Filter, error)) ([]loginsession.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]loginsession.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.LoginSessionFilter) (loginsession.Filter, error) {
	out := loginsession.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		LoginClientTypeID: restfilter.UUID((*restfilter.UUIDInput)(f.LoginClientTypeId)),
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		LastAccessedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.LastAccessedAt)),
		InvalidatedAt:     restfilter.DateTime((*restfilter.DateTimeInput)(f.InvalidatedAt)),
	}
	var err error
	out.Status, err = restfilter.EnumFilter[gen.LoginSessionStatus, loginsession.Status](loginsessionapi.InvalidFilter, (*restfilter.EnumInput[gen.LoginSessionStatus])(f.Status))
	return out, err
}
