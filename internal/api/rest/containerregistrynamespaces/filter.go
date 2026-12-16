package containerregistrynamespacesrest

import (
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	var out registrynamespace.Filter
	var err error
	if out.Images, err = imageRelation(f.Images); err != nil {
		return out, err
	}
	out.Projects = projectRelation(f.Projects)
	out.Labels = labelRelation(f.Labels)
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

func imageRelation(f *gen.ImageRelationFilter) (*registrynamespace.ImageRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &registrynamespace.ImageRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **registrynamespace.ImageFilter
		src *gen.ImageFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c, err := imageFilter(*m.src)
		if err != nil {
			return nil, err
		}
		*m.dst = &c
	}
	return out, nil
}

func imageFilter(f gen.ImageFilter) (registrynamespace.ImageFilter, error) {
	str := func(v *gen.StringFilter) *query.StringFilter { return restfilter.String((*restfilter.StringInput)(v)) }
	id := func(v *gen.UUIDFilter) *query.UUIDFilter { return restfilter.UUID((*restfilter.UUIDInput)(v)) }
	at := func(v *gen.DateTimeFilter) *query.TimeFilter {
		return restfilter.DateTime((*restfilter.DateTimeInput)(v))
	}
	out := registrynamespace.ImageFilter{
		EntityID: id(f.Id), NamespaceID: id(f.NamespaceId), CreatorID: id(f.CreatorId),
		Name: str(f.Name), RegistryHost: str(f.RegistryHost), Project: str(f.Project), Image: str(f.Image), Tag: str(f.Tag),
		Architecture: str(f.Architecture), ConfigDigest: str(f.ConfigDigest), Accelerators: str(f.Accelerators),
		IsLocal: f.IsLocal, Customized: f.Customized,
		LastUsedAt: at(f.LastUsedAt), CreatedAt: at(f.CreatedAt), UpdatedAt: at(f.UpdatedAt),
	}
	var err error
	if out.Type, err = restfilter.EnumFilter[gen.ImageType, registrynamespace.ImageType](registryapi.NamespaceInvalidFilter, (*restfilter.EnumInput[gen.ImageType])(f.Type)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ImageState, lifecycle.State](registryapi.NamespaceInvalidFilter, (*restfilter.EnumInput[gen.ImageState])(f.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.ImageDesiredState, lifecycle.DesiredState](registryapi.NamespaceInvalidFilter, (*restfilter.EnumInput[gen.ImageDesiredState])(f.DesiredState))
	return out, err
}

func projectRelation(f *gen.ProjectContainerRegistryRelationFilter) *registrynamespace.ProjectRelationFilter {
	if f == nil {
		return nil
	}
	out := &registrynamespace.ProjectRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **registrynamespace.ProjectFilter
		src *gen.ProjectContainerRegistryFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		*m.dst = &registrynamespace.ProjectFilter{
			NamespaceID: restfilter.UUID((*restfilter.UUIDInput)(m.src.NamespaceId)),
			ProjectID:   restfilter.UUID((*restfilter.UUIDInput)(m.src.ProjectId)),
			IsDefault:   m.src.IsDefault,
		}
	}
	return out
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

// scopedFilter converts the filter of the scoped search, which has the conditions of the
// global one.
func scopedFilter(f gen.ScopedContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	list, err := adminList(&[]gen.ScopedContainerRegistryNamespaceFilter{f})
	if err != nil {
		return registrynamespace.Filter{}, err
	}
	return globalFilter((*list)[0])
}

// adminList converts the nested list of a scoped filter to the form of the global one.
func adminList(list *[]gen.ScopedContainerRegistryNamespaceFilter) (*[]gen.AdminContainerRegistryNamespaceFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]gen.AdminContainerRegistryNamespaceFilter, len(*list))
	for i, f := range *list {
		g := gen.AdminContainerRegistryNamespaceFilter{
			CreatedAt: f.CreatedAt, DesiredState: f.DesiredState, HasWebhookSecret: f.HasWebhookSecret, Id: f.Id,
			Images: f.Images, IsGlobal: f.IsGlobal, Labels: f.Labels, Namespace: f.Namespace, Projects: f.Projects,
			RegistryId: f.RegistryId, State: f.State, UpdatedAt: f.UpdatedAt,
		}
		var err error
		if g.AND, err = adminList(f.AND); err != nil {
			return nil, err
		}
		if g.OR, err = adminList(f.OR); err != nil {
			return nil, err
		}
		if g.NOT, err = adminList(f.NOT); err != nil {
			return nil, err
		}
		out[i] = g
	}
	return &out, nil
}
