package notificationrulestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ruleRows is the notification_rules table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate and standard.Searchable. The table has no state, so it has
// no soft delete, restore or purge request.
type ruleRows struct {
	s *Store
}

func (ruleRows) Type() entity.Type { return notificationrule.Type() }

func (ruleRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               notificationrule.GetOperation(),
		Update:            notificationrule.UpdateOperation(),
		Purge:             notificationrule.PurgeOperation(),
		BulkGet:           notificationrule.BulkGetOperation(),
		PartialBulkUpdate: notificationrule.PartialBulkUpdateOperation(),
		PartialBulkPurge:  notificationrule.PartialBulkPurgeOperation(),
	}
}

func (ruleRows) ValidateIDs(op errcode.Operation, ids []entity.NotificationRuleID) error {
	return notificationrule.ValidateBulkIDs(op, ids)
}

func (r ruleRows) Read(ctx context.Context, tx pgx.Tx, id entity.NotificationRuleID, op errcode.Operation) (notificationrule.Rule, error) {
	got, err := r.s.q.GetNotificationRule(ctx, tx, id)
	if err != nil {
		return notificationrule.Rule{}, db.TranslateError(err, notificationrule.Type(), op)
	}
	return toRule(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r ruleRows) Lock(ctx context.Context, tx pgx.Tx, id entity.NotificationRuleID, op errcode.Operation) (notificationrule.Rule, error) {
	got, err := r.s.q.LockNotificationRule(ctx, tx, id)
	if err != nil {
		return notificationrule.Rule{}, db.TranslateError(err, notificationrule.Type(), op)
	}
	return toRule(got), nil
}

func (r ruleRows) PurgeRow(id entity.NotificationRuleID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (ruleRows) Updatable(notificationrule.Rule) error { return nil }

func (r ruleRows) UpdateRow(id entity.NotificationRuleID, in notificationrule.UpdateInput) row.Updater[notificationrule.Rule] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (ruleRows) SearchOp() rbac.GlobalOp { return notificationrule.SearchOperation() }

func (r ruleRows) Searcher() *search.Searcher[notificationrule.Rule] { return r.s.searcher }

func (r ruleRows) SearchQuery(in notificationrule.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: ruleColumns(), Skip: in.Skip}, nil
}
