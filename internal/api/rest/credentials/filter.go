package credentialsrest

import (
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/credentials/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// scopedFilter converts the filter of the scoped search. The namespaces and labels conditions
// are not supported and are rejected rather than ignored.
func scopedFilter(f gen.ScopedCredentialFilter) (credential.Filter, error) {
	if f.Namespaces != nil || f.Labels != nil {
		return credential.Filter{}, registryapi.CredentialInvalidFilter("namespaces and labels of a filter are not supported")
	}
	var out credential.Filter
	var err error
	out.Name, out.Type = restfilter.String((*restfilter.StringInput)(f.Name)), restfilter.String((*restfilter.StringInput)(f.Type))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	if out.State, err = restfilter.EnumFilter[gen.CredentialState, lifecycle.State](registryapi.CredentialInvalidFilter, (*restfilter.EnumInput[gen.CredentialState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.CredentialDesiredState, lifecycle.DesiredState](registryapi.CredentialInvalidFilter, (*restfilter.EnumInput[gen.CredentialDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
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
func nested(list *[]gen.ScopedCredentialFilter) ([]credential.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]credential.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
