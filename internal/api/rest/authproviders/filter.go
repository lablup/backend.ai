package authprovidersrest

import (
	"github.com/lablup/backend.ai/internal/api/authproviderapi"
	"github.com/lablup/backend.ai/internal/api/rest/authproviders/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminAuthProviderFilter) (authprovider.Filter, error) {
	var out authprovider.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Slug = restfilter.String((*restfilter.StringInput)(f.Slug))
	out.Kind = restfilter.String((*restfilter.StringInput)(f.Kind))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Enabled = f.Enabled
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	if out.Provisioning, err = restfilter.EnumFilter[gen.AuthProvisioning, string](authproviderapi.InvalidFilter, (*restfilter.EnumInput[gen.AuthProvisioning])(f.Provisioning)); err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminAuthProviderFilter) ([]authprovider.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]authprovider.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
