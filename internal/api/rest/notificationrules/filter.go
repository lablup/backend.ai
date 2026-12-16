package notificationrulesrest

import (
	"github.com/lablup/backend.ai/internal/api/notificationruleapi"
	"github.com/lablup/backend.ai/internal/api/rest/notificationrules/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search. A condition on the channel is refused.
func globalFilter(f gen.AdminNotificationRuleFilter) (notificationrule.Filter, error) {
	var out notificationrule.Filter
	var err error
	if f.Channel != nil {
		return out, notificationruleapi.InvalidFilter(notificationruleapi.UnsupportedChannelFilter)
	}
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.RuleType = restfilter.String((*restfilter.StringInput)(f.RuleType))
	out.ChannelID = restfilter.UUID((*restfilter.UUIDInput)(f.ChannelId))
	out.Enabled = f.Enabled
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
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
func nested(list *[]gen.AdminNotificationRuleFilter) ([]notificationrule.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]notificationrule.Filter, len(*list))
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
