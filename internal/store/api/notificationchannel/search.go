package notificationchannelstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the channels of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in notificationchannel.SearchInput) (query.Result[notificationchannel.Channel], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f notificationchannel.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.NotificationChannelsID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.NotificationChannelsName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.NotificationChannelsType, *f.Type))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.NotificationChannelsEnabled, *f.Enabled))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.NotificationChannelsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.NotificationChannelsUpdatedAt, *f.UpdatedAt))
	}
	if f.Rules != nil {
		cs = append(cs, ruleRelationCond(*f.Rules))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(notificationchannel.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, filterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, filterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, filterCond)...)))
	}
	return search.And(cs...)
}

// ruleChildCond is the condition of a matching mode on the rules. A mode with no condition is
// invalid.
func ruleChildCond(f notificationchannel.RuleFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.NotificationRulesID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.NotificationRulesName, *f.Name))
	}
	if f.RuleType != nil {
		cs = append(cs, search.Match(schema.NotificationRulesRuleType, *f.RuleType))
	}
	if f.ChannelID != nil {
		cs = append(cs, idCond(schema.NotificationRulesChannelID, *f.ChannelID, false))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.NotificationRulesEnabled, *f.Enabled))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.NotificationRulesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.NotificationRulesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// ruleRelationCond turns the condition of a channel search on the rules of the channel into a
// condition on the channel: some is an Exists, none its negation, every the negation of an
// Exists of the rules that do not match, so a channel with no rule satisfies it, and exists
// tells whether there is a rule at all.
func ruleRelationCond(r notificationchannel.RuleRelationFilter) search.Cond {
	join := schema.NotificationRulesChannelID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, ruleChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, ruleChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(ruleChildCond(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}
