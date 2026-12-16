package loginhistoryrest

import (
	"github.com/lablup/backend.ai/internal/api/loginhistoryapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginhistory/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
)

func globalFilter(f gen.AdminLoginHistoryFilter) (loginhistory.Filter, error) {
	out, err := baseFilter(gen.LoginHistoryFilter{
		CreatedAt: f.CreatedAt, DomainId: f.DomainId, Id: f.Id, Result: f.Result, UserId: f.UserId,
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

func scopedFilter(f gen.ScopedLoginHistoryFilter) (loginhistory.Filter, error) {
	out, err := baseFilter(gen.LoginHistoryFilter{
		CreatedAt: f.CreatedAt, DomainId: f.DomainId, Id: f.Id, Result: f.Result, UserId: f.UserId,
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
func nested[F any](list *[]F, convert func(F) (loginhistory.Filter, error)) ([]loginhistory.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]loginhistory.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.LoginHistoryFilter) (loginhistory.Filter, error) {
	out := loginhistory.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		DomainID:  restfilter.UUID((*restfilter.UUIDInput)(f.DomainId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	out.Result, err = restfilter.EnumFilter[gen.LoginAttemptResult, loginhistory.Result](loginhistoryapi.InvalidFilter, (*restfilter.EnumInput[gen.LoginAttemptResult])(f.Result))
	return out, err
}
