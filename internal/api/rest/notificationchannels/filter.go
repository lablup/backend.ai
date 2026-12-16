package notificationchannelsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/notificationchannels/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminNotificationChannelFilter) (notificationchannel.Filter, error) {
	var out notificationchannel.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Type = restfilter.String((*restfilter.StringInput)(f.Type))
	out.Enabled = f.Enabled
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.Rules = ruleRelation(f.Rules)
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
func nested(list *[]gen.AdminNotificationChannelFilter) ([]notificationchannel.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]notificationchannel.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func ruleRelation(f *gen.NotificationRuleRelationFilter) *notificationchannel.RuleRelationFilter {
	if f == nil {
		return nil
	}
	out := &notificationchannel.RuleRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **notificationchannel.RuleFilter
		src *gen.NotificationRuleFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := notificationchannel.RuleFilter{
			EntityID:  restfilter.UUID((*restfilter.UUIDInput)(m.src.Id)),
			Name:      restfilter.String((*restfilter.StringInput)(m.src.Name)),
			RuleType:  restfilter.String((*restfilter.StringInput)(m.src.RuleType)),
			ChannelID: restfilter.UUID((*restfilter.UUIDInput)(m.src.ChannelId)),
			Enabled:   m.src.Enabled,
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(m.src.CreatedAt)),
			UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(m.src.UpdatedAt)),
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
