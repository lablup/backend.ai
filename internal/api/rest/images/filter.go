package imagesrest

import (
	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/rest/images/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// baseFilter converts the fields of the entity.
func baseFilter(f gen.ImageFilter) (image.Filter, error) {
	out := image.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), NamespaceID: restfilter.UUID((*restfilter.UUIDInput)(f.NamespaceId)), CreatorID: restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId)),
		IsLocal: f.IsLocal, Customized: f.Customized,
		LastUsedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.LastUsedAt)), CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	out.Name, out.RegistryHost, out.Project, out.Image = restfilter.String((*restfilter.StringInput)(f.Name)), restfilter.String((*restfilter.StringInput)(f.RegistryHost)), restfilter.String((*restfilter.StringInput)(f.Project)), restfilter.String((*restfilter.StringInput)(f.Image))
	out.Tag, out.Architecture, out.ConfigDigest = restfilter.String((*restfilter.StringInput)(f.Tag)), restfilter.String((*restfilter.StringInput)(f.Architecture)), restfilter.String((*restfilter.StringInput)(f.ConfigDigest))
	out.Accelerators = restfilter.String((*restfilter.StringInput)(f.Accelerators))
	var err error
	if out.Type, err = restfilter.EnumFilter[gen.ImageType, image.Type](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageType])(f.Type)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ImageState, lifecycle.State](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.ImageDesiredState, lifecycle.DesiredState](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	return out, nil
}

// topFilter converts the fields and the relation conditions both top-level filters share.
func topFilter(f gen.ImageFilter, aliases *gen.ImageAliasRelationFilter, labels *gen.EntityLabelRelationFilter) (image.Filter, error) {
	out, err := baseFilter(f)
	if err != nil {
		return out, err
	}
	out.Aliases = aliasRelation(aliases)
	out.Labels = labelRelation(labels)
	return out, nil
}

func adminFilter(f gen.AdminImageFilter) (image.Filter, error) {
	out, err := topFilter(gen.ImageFilter{
		Accelerators: f.Accelerators, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Customized: f.Customized, DesiredState: f.DesiredState, Id: f.Id, Image: f.Image,
		IsLocal: f.IsLocal, LastUsedAt: f.LastUsedAt, Name: f.Name, NamespaceId: f.NamespaceId, Project: f.Project,
		RegistryHost: f.RegistryHost, State: f.State, Tag: f.Tag, Type: f.Type, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	if err != nil {
		return out, err
	}
	for _, m := range []struct {
		dst *[]image.Filter
		src *[]gen.AdminImageFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(*m.src))
		for i, n := range *m.src {
			if list[i], err = adminFilter(n); err != nil {
				return out, err
			}
		}
		*m.dst = list
	}
	return out, nil
}

func scopedFilter(f gen.ScopedImageFilter) (image.Filter, error) {
	out, err := topFilter(gen.ImageFilter{
		Accelerators: f.Accelerators, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Customized: f.Customized, DesiredState: f.DesiredState, Id: f.Id, Image: f.Image,
		IsLocal: f.IsLocal, LastUsedAt: f.LastUsedAt, Name: f.Name, NamespaceId: f.NamespaceId, Project: f.Project,
		RegistryHost: f.RegistryHost, State: f.State, Tag: f.Tag, Type: f.Type, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	if err != nil {
		return out, err
	}
	for _, m := range []struct {
		dst *[]image.Filter
		src *[]gen.ScopedImageFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(*m.src))
		for i, n := range *m.src {
			if list[i], err = scopedFilter(n); err != nil {
				return out, err
			}
		}
		*m.dst = list
	}
	return out, nil
}

// publicFilter converts the filter of the public search: the fields of the entity.
func publicFilter(f gen.ImageFilter) (image.Filter, error) { return baseFilter(f) }

func aliasFilter(f *gen.ImageAliasFilter) image.AliasFilter {
	return image.AliasFilter{FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Alias: restfilter.String((*restfilter.StringInput)(f.Alias))}
}

func aliasRelation(f *gen.ImageAliasRelationFilter) *image.AliasRelationFilter {
	if f == nil {
		return nil
	}
	out := &image.AliasRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **image.AliasFilter
		src *gen.ImageAliasFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := aliasFilter(m.src)
		*m.dst = &c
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

// labelInput converts the generated label filter to the input of restfilter.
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
