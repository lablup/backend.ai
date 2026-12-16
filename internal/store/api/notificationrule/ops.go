package notificationrulestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a rule with its permission graph node in the global scope. The gate is the
// global CREATE and the READ of the channel. The rule type must be one of Types and the
// template must render with its data. A rule that is made enabled sends the changes after its
// creation only.
func (s *Store) Create(ctx context.Context, in notificationrule.CreateInput) (notificationrule.Rule, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the rule it made.
type createWrite struct {
	s  *Store
	in notificationrule.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: notificationrule.CreateOperation()}
}

func (w createWrite) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.SingleRequirement{Op: notificationchannel.GetOperation(), ID: w.in.ChannelID.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (notificationrule.Rule, error) {
	if err := w.in.Validate(); err != nil {
		return notificationrule.Rule{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, actor: actorOf(ctx)})
}

func (createWrite) AuditTargets(v notificationrule.Rule) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a rule, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.NotificationRuleID) (notificationrule.Rule, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each rule of ids. One the acting user cannot read or that does not exist is in
// Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.NotificationRuleID) (query.Partial[entity.NotificationRuleID, notificationrule.Rule], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays and a description sent as null
// is cleared. The rule type and the channel do not change. A rule that is turned on again
// sends the changes after that time only.
func (s *Store) Update(ctx context.Context, id entity.NotificationRuleID, in notificationrule.UpdateInput) (notificationrule.Rule, error) {
	return standard.Update(ctx, s.std, s.rows, notificationrule.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each rule of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []notificationrule.UpdateItem) (query.Partial[entity.NotificationRuleID, notificationrule.Rule], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row, its deliveries and its graph node in the request, and returns the row
// as it was.
func (s *Store) Purge(ctx context.Context, id entity.NotificationRuleID) (notificationrule.Rule, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each rule of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.NotificationRuleID) (query.Partial[entity.NotificationRuleID, notificationrule.Rule], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// Types lists the rule types with the JSON Schema of their data. Any authenticated caller reads
// it.
func (*Store) Types(context.Context) ([]notificationrule.TypeInfo, error) {
	return notificationrule.Types(), nil
}
