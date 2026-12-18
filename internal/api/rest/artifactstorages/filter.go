package artifactstoragesrest

import (
	"github.com/lablup/backend.ai/internal/api/artifactstorageapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifactstorages/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminArtifactStorageFilter) (artifactstorage.Filter, error) {
	var out artifactstorage.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Type = restfilter.String((*restfilter.StringInput)(f.Type))
	out.StorageProxyName = restfilter.String((*restfilter.StringInput)(f.StorageProxyName))
	out.CredentialID = restfilter.UUID((*restfilter.UUIDInput)(f.CredentialId))
	out.IsDefault = f.IsDefault
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	if f.Settings != nil {
		raw, err := settingsOf(errcode.Search, *f.Settings)
		if err != nil {
			return out, err
		}
		if out.Settings, err = artifactstorageapi.SettingsConds(raw); err != nil {
			return out, err
		}
	}
	out.Namespaces = namespaceRelation(f.Namespaces)
	out.Labels = labelRelation(f.Labels)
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
func nested(list *[]gen.AdminArtifactStorageFilter) ([]artifactstorage.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifactstorage.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func namespaceRelation(f *gen.StorageNamespaceRelationFilter) *artifactstorage.NamespaceRelationFilter {
	if f == nil {
		return nil
	}
	out := &artifactstorage.NamespaceRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **artifactstorage.NamespaceFilter
		src *gen.StorageNamespaceFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := artifactstorage.NamespaceFilter{
			EntityID:          restfilter.UUID((*restfilter.UUIDInput)(m.src.Id)),
			ArtifactStorageID: restfilter.UUID((*restfilter.UUIDInput)(m.src.ArtifactStorageId)),
			Namespace:         restfilter.String((*restfilter.StringInput)(m.src.Namespace)),
			CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(m.src.CreatedAt)),
			UpdatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(m.src.UpdatedAt)),
		}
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
