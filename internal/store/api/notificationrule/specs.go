package notificationrulestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/notificationrule/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

// createSpec is the row.EntityCreator of a rule: the row, the node and the global scope that
// owns and governs it.
type createSpec struct {
	s     *Store
	in    notificationrule.CreateInput
	actor *entity.UserID
}

// actorOf returns the acting user, nil when the context has none.
func actorOf(ctx context.Context) *entity.UserID {
	if u, ok := requestctx.ActingUser(ctx); ok {
		id := u.ID
		return &id
	}
	return nil
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (notificationrule.Rule, error) {
	enabled := true
	if c.in.Enabled != nil {
		enabled = *c.in.Enabled
	}
	created, err := c.s.q.CreateNotificationRule(ctx, tx, sqlgen.CreateNotificationRuleParams{
		Name:            c.in.Name,
		Description:     text(c.in.Description),
		RuleType:        c.in.RuleType,
		ChannelID:       c.in.ChannelID,
		MessageTemplate: c.in.MessageTemplate,
		Enabled:         enabled,
		CreatedBy:       c.actor,
	})
	if err != nil {
		return notificationrule.Rule{}, db.TranslateError(err, notificationrule.Type(), errcode.Create)
	}
	return toRule(created), nil
}

func (createSpec) Target(v notificationrule.Rule) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(notificationrule.Rule) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{channelExists{q: c.s.q, id: c.in.ChannelID}}
}

// channelExists is violated when the channel of the rule does not exist. The share lock keeps
// the channel while the rule is written.
type channelExists struct {
	q  *sqlgen.Queries
	id entity.NotificationChannelID
}

func (c channelExists) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	_, found, err := db.Optional(c.q.ShareNotificationChannel(ctx, tx, c.id))
	if err != nil {
		return false, db.TranslateError(err, notificationrule.Type(), errcode.Create)
	}
	return !found, nil
}

func (channelExists) Err() error { return notificationrule.ChannelMissing() }

// updateSpec is the row.Updater of the fields a user edits. The row lock serializes the
// updates of one rule, so the template is checked against the rule type the statement writes.
type updateSpec struct {
	s  *Store
	id entity.NotificationRuleID
	in notificationrule.UpdateInput
}

// ruleOffReason is the error message of a delivery given up when its rule is turned on again.
const ruleOffReason = "rule was turned off"

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[notificationrule.Rule], error) {
	s := u.s
	var none row.Updated[notificationrule.Rule]
	cur, found, err := db.Optional(s.q.LockNotificationRule(ctx, tx, u.id))
	if err != nil {
		return none, db.TranslateError(err, notificationrule.Type(), errcode.Update)
	}
	if !found {
		return none, nil
	}
	p := sqlgen.UpdateNotificationRuleParams{ID: u.id}
	if v := u.in.Name; v != nil {
		p.Name = pgtype.Text{String: *v, Valid: true}
	}
	if !u.in.Description.IsOmitted() {
		p.SetDescription = true
		if v, ok := u.in.Description.Get(); ok {
			p.Description = pgtype.Text{String: v, Valid: true}
		}
	}
	if v := u.in.MessageTemplate; v != nil {
		if err := notificationrule.CheckTemplate(errcode.Update, cur.RuleType, *v); err != nil {
			return none, err
		}
		p.MessageTemplate = pgtype.Text{String: *v, Valid: true}
	}
	if v := u.in.Enabled; v != nil {
		p.Enabled = pgtype.Bool{Bool: *v, Valid: true}
	}
	r, err := s.q.UpdateNotificationRule(ctx, tx, p)
	if err != nil {
		return none, db.TranslateError(err, notificationrule.Type(), errcode.Update)
	}
	if !cur.Enabled && r.Enabled {
		if _, err := s.q.GiveUpPendingDeliveries(ctx, tx, sqlgen.GiveUpPendingDeliveriesParams{ErrorMessage: pgtype.Text{String: ruleOffReason, Valid: true}, RuleID: u.id}); err != nil {
			return none, db.TranslateError(err, notificationrule.Type(), errcode.Update)
		}
	}
	return row.Updated[notificationrule.Rule]{Value: toRule(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a rule. The deliveries go with the row by the foreign key.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.NotificationRuleID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeNotificationRule(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, notificationrule.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
