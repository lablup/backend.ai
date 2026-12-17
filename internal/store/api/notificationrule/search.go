package notificationrulestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the rules of the whole table (a superadmin or a monitor). It reads from
// the standby when the standby replayed the write positions of the request. A read records no
// audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in notificationrule.SearchInput) (query.Result[notificationrule.Rule], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f notificationrule.Filter) search.Cond {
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
	if f.Labels != nil {
		cs = append(cs, search.Labels(notificationrule.Type(), *f.Labels))
	}
	if f.Channel != nil {
		cs = append(cs, channelRelation().Cond(*f.Channel))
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

// channelRelation registers the channel of a rule: the to-one relation from the channel id of
// the rule to the channel row.
func channelRelation() search.Relation[notificationrule.ChannelFilter] {
	return search.NewRelation(channelCond, search.Link{Child: schema.NotificationChannelsID, Parent: schema.NotificationRulesChannelID})
}

// channelCond turns a filter on the channel of a rule into a condition.
func channelCond(f notificationrule.ChannelFilter) search.Cond {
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
	return search.And(cs...)
}

// SearchInChannel reads one page of the rules of a channel. The gate is the READ of the channel
// and the global search of the rules. A channel that does not exist is NotFound. It reads from
// the standby when the standby replayed the write positions of the request and records no audit
// entry.
func (s *Store) SearchInChannel(ctx context.Context, channel entity.NotificationChannelID, in notificationrule.SearchInput) (query.Result[notificationrule.Rule], error) {
	return pipeline.Read(ctx, s.std.Pipeline, channelRulesRead{s: s, channel: channel, in: in})
}

// channelRulesRead is the read of SearchInChannel.
type channelRulesRead struct {
	s       *Store
	channel entity.NotificationChannelID
	in      notificationrule.SearchInput
}

func (r channelRulesRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: notificationchannel.GetOperation(), ID: r.channel.Runtime()}
}

func (channelRulesRead) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.GlobalRequirement{Op: notificationrule.SearchOperation()}}
}

func (channelRulesRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r channelRulesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[notificationrule.Rule], error) {
	if _, err := r.s.q.GetNotificationChannelID(ctx, tx, r.channel); err != nil {
		return query.Result[notificationrule.Rule]{}, db.TranslateError(err, notificationchannel.Type(), errcode.Read)
	}
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[notificationrule.Rule]{}, err
	}
	q.Where = search.And(search.Eq(schema.NotificationRulesChannelID, r.channel), q.Where)
	return r.s.searcher.Global(ctx, tx, q)
}

// Deliveries reads one page of the deliveries of a rule, the newest first. The gate is the READ
// of the rule. A rule that does not exist is NotFound. It reads from the standby when the
// standby replayed the write positions of the request and records no audit entry.
func (s *Store) Deliveries(ctx context.Context, rule entity.NotificationRuleID, in notificationrule.DeliveryInput) (query.Result[notificationrule.Delivery], error) {
	return pipeline.Read(ctx, s.std.Pipeline, deliveriesRead{s: s, rule: rule, in: in})
}

// deliveriesRead is the read of Deliveries.
type deliveriesRead struct {
	s    *Store
	rule entity.NotificationRuleID
	in   notificationrule.DeliveryInput
}

func (r deliveriesRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: notificationrule.GetOperation(), ID: r.rule.Runtime()}
}

func (deliveriesRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r deliveriesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[notificationrule.Delivery], error) {
	if _, err := r.s.q.GetNotificationRule(ctx, tx, r.rule); err != nil {
		return query.Result[notificationrule.Delivery]{}, db.TranslateError(err, notificationrule.Type(), errcode.Read)
	}
	return r.s.deliverySearcher.Global(ctx, tx, r.query())
}

// query is the search of the deliveries of the rule: the newest first.
func (r deliveriesRead) query() search.Query {
	return search.Query{
		Where:   search.Eq(schema.NotificationDeliveriesRuleID, r.rule),
		Order:   []search.OrderBy{{Ref: search.Col(schema.NotificationDeliveriesCreatedAt), Direction: query.Desc}},
		Page:    r.in.Page,
		Columns: deliveryColumns(),
		Skip:    r.in.Skip,
	}
}
