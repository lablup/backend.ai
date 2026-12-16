package storagevolumesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storagevolumes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagevolumeapi"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminStorageVolumeFilter) (storagevolume.Filter, error) {
	out := storagevolume.Filter{
		EntityID:         restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:             restfilter.String((*restfilter.StringInput)(f.Name)),
		StorageBackendID: restfilter.UUID((*restfilter.UUIDInput)(f.StorageBackendId)),
		StorageGroupID:   restfilter.UUID((*restfilter.UUIDInput)(f.StorageGroupId)),
		CreatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		DeletedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.DeletedAt)),
		Labels:           labelRelation(f.Labels),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.StorageVolumeState, lifecycle.State](storagevolumeapi.InvalidFilter, (*restfilter.EnumInput[gen.StorageVolumeState])(f.State)); err != nil {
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

func nested(list *[]gen.AdminStorageVolumeFilter) ([]storagevolume.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storagevolume.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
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
