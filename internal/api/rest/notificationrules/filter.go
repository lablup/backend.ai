package notificationrulesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/notificationrules/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminNotificationRuleFilter) (notificationrule.Filter, error) {
	var out notificationrule.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.RuleType = restfilter.String((*restfilter.StringInput)(f.RuleType))
	out.ChannelID = restfilter.UUID((*restfilter.UUIDInput)(f.ChannelId))
	out.Enabled = f.Enabled
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.Labels = labelRelation(f.Labels)
	out.Channel = channelRelation(f.Channel)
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

// channelRelation converts the filter on the channel of a rule.
func channelRelation(f *gen.NotificationChannelRelationFilter) *query.Relation[notificationrule.ChannelFilter] {
	if f == nil {
		return nil
	}
	one := func(c *gen.NotificationChannelFilter) *notificationrule.ChannelFilter {
		if c == nil {
			return nil
		}
		return &notificationrule.ChannelFilter{
			EntityID: restfilter.UUID((*restfilter.UUIDInput)(c.Id)), Name: restfilter.String((*restfilter.StringInput)(c.Name)),
			Type: restfilter.String((*restfilter.StringInput)(c.Type)), Enabled: c.Enabled,
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(c.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(c.UpdatedAt)),
		}
	}
	return &query.Relation[notificationrule.ChannelFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}
