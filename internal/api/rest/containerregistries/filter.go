package containerregistriesrest

import (
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// globalFilter converts the filter of the search. The settings, namespaces and labels
// conditions are not supported and are rejected rather than ignored.
func globalFilter(f gen.AdminContainerRegistryFilter) (containerregistry.Filter, error) {
	if f.Settings != nil || f.Namespaces != nil || f.Labels != nil {
		return containerregistry.Filter{}, registryapi.InvalidFilter("settings, namespaces and labels of a filter are not supported")
	}
	var out containerregistry.Filter
	var err error
	out.RegistryName = restfilter.String((*restfilter.StringInput)(f.RegistryName))
	out.URL = restfilter.String((*restfilter.StringInput)(f.Url))
	out.Type = restfilter.String((*restfilter.StringInput)(f.Type))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.SslVerify = f.SslVerify
	if out.State, err = restfilter.EnumFilter[gen.ContainerRegistryState, lifecycle.State](registryapi.InvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.ContainerRegistryDesiredState, lifecycle.DesiredState](registryapi.InvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryDesiredState])(f.DesiredState)); err != nil {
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
func nested(list *[]gen.AdminContainerRegistryFilter) ([]containerregistry.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]containerregistry.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
