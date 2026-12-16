package storagebackendsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storagebackends/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
)

// backendFilter converts the filter of the backend search.
func backendFilter(f gen.AdminStorageBackendFilter) storagebackend.Filter {
	out := storagebackend.Filter{
		EntityID:             restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:                 restfilter.String((*restfilter.StringInput)(f.Name)),
		StorageBackendTypeID: restfilter.UUID((*restfilter.UUIDInput)(f.StorageBackendTypeId)),
		CreatedAt:            restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:            restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Labels:               labelRelation(f.Labels),
	}
	if f.AND != nil {
		for _, n := range *f.AND {
			out.And = append(out.And, backendFilter(n))
		}
	}
	if f.OR != nil {
		for _, n := range *f.OR {
			out.Or = append(out.Or, backendFilter(n))
		}
	}
	if f.NOT != nil {
		for _, n := range *f.NOT {
			out.Not = append(out.Not, backendFilter(n))
		}
	}
	return out
}

// typeFilter converts the filter of the backend type search.
func typeFilter(f gen.AdminStorageBackendTypeFilter) storagebackend.TypeFilter {
	out := storagebackend.TypeFilter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	if f.AND != nil {
		for _, n := range *f.AND {
			out.And = append(out.And, typeFilter(n))
		}
	}
	if f.OR != nil {
		for _, n := range *f.OR {
			out.Or = append(out.Or, typeFilter(n))
		}
	}
	if f.NOT != nil {
		for _, n := range *f.NOT {
			out.Not = append(out.Not, typeFilter(n))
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
