package appconfigallowlistitemsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// labels converts the labels filter of the generated type, which holds pointers of the
// generated filter types, to the filter of the search.
func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	one := func(l *gen.EntityLabelFilter) *restfilter.LabelInput {
		if l == nil {
			return nil
		}
		return &restfilter.LabelInput{
			CreatedAt:  (*restfilter.DateTimeInput)(l.CreatedAt),
			EntityID:   (*restfilter.UUIDInput)(l.EntityId),
			EntityType: (*restfilter.StringInput)(l.EntityType),
			ID:         (*restfilter.UUIDInput)(l.Id),
			Key:        (*restfilter.StringInput)(l.Key),
			UpdatedAt:  (*restfilter.DateTimeInput)(l.UpdatedAt),
			Value:      (*restfilter.StringInput)(l.Value),
		}
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{Every: one(f.Every), Exists: f.Exists, None: one(f.None), Some: one(f.Some)})
}
