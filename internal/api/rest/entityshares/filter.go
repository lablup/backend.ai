package entitysharesrest

import (
	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/rest/entityshares/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
)

func scopedFilter(f gen.ScopedEntityShareFilter) (entityshare.Filter, error) {
	out := entityshare.Filter{
		EntityID:       restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		TargetType:     restfilter.String((*restfilter.StringInput)(f.TargetEntityType)),
		TargetID:       restfilter.UUID((*restfilter.UUIDInput)(f.TargetEntityId)),
		SharerUserID:   restfilter.UUID((*restfilter.UUIDInput)(f.SharerUserId)),
		RecipientType:  restfilter.String((*restfilter.StringInput)(f.RecipientEntityType)),
		RecipientID:    restfilter.UUID((*restfilter.UUIDInput)(f.RecipientEntityId)),
		RecipientEmail: restfilter.String((*restfilter.StringInput)(f.RecipientEmail)),
		ExpiresAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.ExpiresAt)),
		CreatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	out.Status, err = restfilter.EnumFilter[gen.EntityShareStatus, entityshare.Status](entityshareapi.InvalidFilter, (*restfilter.EnumInput[gen.EntityShareStatus])(f.Status))
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.ScopedEntityShareFilter) ([]entityshare.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]entityshare.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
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

func labelRelationInput(f gen.EntityLabelRelationFilter) *restfilter.LabelRelationInput {
	return &restfilter.LabelRelationInput{Every: labelInput(f.Every), Exists: f.Exists, None: labelInput(f.None), Some: labelInput(f.Some)}
}
