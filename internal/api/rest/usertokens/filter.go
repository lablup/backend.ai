package usertokensrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/usertokens/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/usertokenapi"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

func globalFilter(f gen.AdminUserTokenFilter) (usertoken.Filter, error) {
	out, err := baseFilter(gen.UserTokenFilter{
		CreatedAt: f.CreatedAt, ExpiresAt: f.ExpiresAt, Id: f.Id, Kind: f.Kind, LastUsedAt: f.LastUsedAt,
		Name: f.Name, RevokedAt: f.RevokedAt, UserId: f.UserId,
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

func scopedFilter(f gen.ScopedUserTokenFilter) (usertoken.Filter, error) {
	out, err := baseFilter(gen.UserTokenFilter{
		CreatedAt: f.CreatedAt, ExpiresAt: f.ExpiresAt, Id: f.Id, Kind: f.Kind, LastUsedAt: f.LastUsedAt,
		Name: f.Name, RevokedAt: f.RevokedAt, UserId: f.UserId,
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
func nested[F any](list *[]F, convert func(F) (usertoken.Filter, error)) ([]usertoken.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]usertoken.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.UserTokenFilter) (usertoken.Filter, error) {
	out := usertoken.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		Name:       restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt:  restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		ExpiresAt:  restfilter.DateTime((*restfilter.DateTimeInput)(f.ExpiresAt)),
		LastUsedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.LastUsedAt)),
		RevokedAt:  restfilter.DateTime((*restfilter.DateTimeInput)(f.RevokedAt)),
	}
	var err error
	out.Kind, err = restfilter.EnumFilter[gen.UserTokenKind, usertoken.Kind](usertokenapi.InvalidFilter, (*restfilter.EnumInput[gen.UserTokenKind])(f.Kind))
	return out, err
}
