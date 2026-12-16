package storagenamespacesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storagenamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminStorageNamespaceFilter) storagenamespace.Filter {
	return storagenamespace.Filter{
		EntityID:          restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		ArtifactStorageID: restfilter.UUID((*restfilter.UUIDInput)(f.ArtifactStorageId)),
		Namespace:         restfilter.String((*restfilter.StringInput)(f.Namespace)),
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Labels:            labelRelation(f.Labels),
		And:               nested(f.AND),
		Or:                nested(f.OR),
		Not:               nested(f.NOT),
	}
}

func nested(list *[]gen.AdminStorageNamespaceFilter) []storagenamespace.Filter {
	if list == nil {
		return nil
	}
	out := make([]storagenamespace.Filter, len(*list))
	for i, f := range *list {
		out[i] = globalFilter(f)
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
