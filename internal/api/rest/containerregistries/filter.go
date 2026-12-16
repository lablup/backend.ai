package containerregistriesrest

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminContainerRegistryFilter) (containerregistry.Filter, error) {
	var out containerregistry.Filter
	var err error
	if f.Settings != nil {
		raw, err := json.Marshal(*f.Settings)
		if err != nil {
			return out, registryapi.InvalidFilter("settings of a filter is not valid JSON")
		}
		if out.Settings, err = registryapi.SettingsConds(raw); err != nil {
			return out, err
		}
	}
	if out.Namespaces, err = namespaceRelation(f.Namespaces); err != nil {
		return out, err
	}
	out.Labels = labelRelation(f.Labels)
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

func namespaceRelation(f *gen.ContainerRegistryNamespaceRelationFilter) (*containerregistry.NamespaceRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &containerregistry.NamespaceRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **containerregistry.NamespaceFilter
		src *gen.ContainerRegistryNamespaceFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c, err := namespaceFilter(*m.src)
		if err != nil {
			return nil, err
		}
		*m.dst = &c
	}
	return out, nil
}

func namespaceFilter(f gen.ContainerRegistryNamespaceFilter) (containerregistry.NamespaceFilter, error) {
	out := containerregistry.NamespaceFilter{
		EntityID:         restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		RegistryID:       restfilter.UUID((*restfilter.UUIDInput)(f.RegistryId)),
		Namespace:        restfilter.String((*restfilter.StringInput)(f.Namespace)),
		HasWebhookSecret: f.HasWebhookSecret,
		IsGlobal:         f.IsGlobal,
		CreatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](registryapi.InvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryNamespaceState])(f.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](registryapi.InvalidFilter, (*restfilter.EnumInput[gen.ContainerRegistryNamespaceDesiredState])(f.DesiredState))
	return out, err
}

func labelRelation(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Every: labelInput(f.Every), Exists: f.Exists, None: labelInput(f.None), Some: labelInput(f.Some),
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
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
