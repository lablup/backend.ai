package containerregistrynamespacesrest

import (
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// globalFilter converts the filter of the search. The images, projects and labels conditions
// are not supported and are rejected rather than ignored.
func globalFilter(f gen.AdminContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	if f.Images != nil || f.Projects != nil || f.Labels != nil {
		return registrynamespace.Filter{}, registryapi.NamespaceInvalidFilter("images, projects and labels of a filter are not supported")
	}
	var out registrynamespace.Filter
	var err error
	out.Namespace = restfilter.String((*restfilter.StringInput)(f.Namespace))
	out.EntityID, out.RegistryID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.RegistryId))
	out.HasWebhookSecret, out.IsGlobal = f.HasWebhookSecret, f.IsGlobal
	if out.State, err = restfilter.EnumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](registryapi.NamespaceInvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryNamespaceState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](registryapi.NamespaceInvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryNamespaceDesiredState])(f.DesiredState)); err != nil {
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
func nested(list *[]gen.AdminContainerRegistryNamespaceFilter) ([]registrynamespace.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]registrynamespace.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
