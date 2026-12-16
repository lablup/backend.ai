package notificationrulestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// TestTarget decides the send of a test message of the rule and returns the rule. The gate is
// the UPDATE of the rule, and the audit entry names the rule. The caller reads the channel,
// which needs its READ, and sends after the transaction commits; no delivery is recorded.
func (s *Store) TestTarget(ctx context.Context, id entity.NotificationRuleID) (notificationrule.Rule, error) {
	return pipeline.Write(ctx, s.std.Pipeline, testWrite{s: s, id: id})
}

// testWrite is the write of TestTarget. The audit entry names the rule of the requirement.
type testWrite struct {
	s  *Store
	id entity.NotificationRuleID
}

func (w testWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: notificationrule.TestOperation(), ID: w.id.Runtime()}
}

func (w testWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (notificationrule.Rule, error) {
	got, err := w.s.q.GetNotificationRule(ctx, tx, w.id)
	if err != nil {
		return notificationrule.Rule{}, db.TranslateError(err, notificationrule.Type(), notificationrule.TestOperation().CodeOperation)
	}
	return toRule(got), nil
}
