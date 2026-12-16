package notificationchannelstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// TestTarget decides the send of a test message through the channel and returns where it goes,
// with the secret decrypted. The gate is the UPDATE of the channel, and the audit entry names
// the channel. It makes no call outside: the caller sends after the transaction commits, and no
// delivery is recorded.
func (s *Store) TestTarget(ctx context.Context, id entity.NotificationChannelID) (notificationdispatch.Channel, error) {
	return pipeline.Write(ctx, s.std.Pipeline, testWrite{target: target{s: s, id: id, op: notificationchannel.TestOperation()}})
}

// SendTarget decides the use of the channel by the test message of a rule and returns where it
// goes, with the secret decrypted. The gate is the READ of the channel. It records no audit
// entry.
func (s *Store) SendTarget(ctx context.Context, id entity.NotificationChannelID) (notificationdispatch.Channel, error) {
	return pipeline.Read(ctx, s.std.Pipeline, target{s: s, id: id, op: notificationchannel.GetOperation()})
}

// target reads where a channel sends, after the gate of op.
type target struct {
	s  *Store
	id entity.NotificationChannelID
	op rbac.SingleOp
}

func (t target) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: t.op, ID: t.id.Runtime()}
}

func (target) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (t target) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (notificationdispatch.Channel, error) {
	code := t.op.CodeOperation
	got, err := t.s.q.GetNotificationChannel(ctx, tx, t.id)
	if err != nil {
		return notificationdispatch.Channel{}, db.TranslateError(err, notificationchannel.Type(), code)
	}
	plain, err := t.s.decryptSecret(ctx, got.Secret)
	if err != nil {
		return notificationdispatch.Channel{}, errcode.NewEntity(notificationchannel.Type(), code, errcode.Internal).Wrap(err)
	}
	return notificationdispatch.Channel{Type: got.Type, Settings: got.Settings, Secret: string(plain)}, nil
}

// testWrite is the write of TestTarget: it reads the target as target does. The audit entry
// names the channel of the requirement.
type testWrite struct {
	target
}

func (w testWrite) Write(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (notificationdispatch.Channel, error) {
	return w.Read(ctx, tx, g)
}
