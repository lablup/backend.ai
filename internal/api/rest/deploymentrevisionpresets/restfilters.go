package deploymentrevisionpresetsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/deploymentrevisionpresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
)

// labelInput converts the labels filter of the generated type, which holds pointers of the
// generated filter types, to the input of restfilter.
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

func labelRelationInput(f gen.EntityLabelRelationFilter) *restfilter.LabelRelationInput {
	return &restfilter.LabelRelationInput{Every: labelInput(f.Every), Exists: f.Exists, None: labelInput(f.None), Some: labelInput(f.Some)}
}
