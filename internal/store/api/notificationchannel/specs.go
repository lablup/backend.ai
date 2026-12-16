package notificationchannelstore

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/notificationchannel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

// createSpec is the row.EntityCreator of a channel: the row, the node and the global scope that
// owns and governs it. The settings are the validated ones and the secret the stored form.
type createSpec struct {
	s        *Store
	in       notificationchannel.CreateInput
	settings entityext.Settings
	secret   pgtype.Text
	actor    *entity.UserID
}

// actorOf returns the acting user, nil when the context has none.
func actorOf(ctx context.Context) *entity.UserID {
	if u, ok := requestctx.ActingUser(ctx); ok {
		id := u.ID
		return &id
	}
	return nil
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (notificationchannel.Channel, error) {
	enabled := true
	if c.in.Enabled != nil {
		enabled = *c.in.Enabled
	}
	created, err := c.s.q.CreateNotificationChannel(ctx, tx, sqlgen.CreateNotificationChannelParams{
		Name:        c.in.Name,
		Description: text(c.in.Description),
		Type:        c.in.Type,
		Settings:    c.settings.JSON(),
		Secret:      c.secret,
		Enabled:     enabled,
		CreatedBy:   c.actor,
	})
	if err != nil {
		return notificationchannel.Channel{}, db.TranslateError(err, notificationchannel.Type(), errcode.Create)
	}
	return toChannel(created), nil
}

func (createSpec) Target(v notificationchannel.Channel) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(notificationchannel.Channel) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. The row lock serializes the
// updates of one channel, so the type the settings and the secret are checked against is the
// type the statement writes. An update that turns the channel on again gives up the pending
// deliveries of its rules in the same transaction.
type updateSpec struct {
	s  *Store
	id entity.NotificationChannelID
	in notificationchannel.UpdateInput
}

// channelOffReason is the error message of a delivery given up when its channel is turned on again.
const channelOffReason = "channel was turned off"

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[notificationchannel.Channel], error) {
	s := u.s
	var none row.Updated[notificationchannel.Channel]
	cur, found, err := db.Optional(s.q.LockNotificationChannel(ctx, tx, u.id))
	if err != nil {
		return none, db.TranslateError(err, notificationchannel.Type(), errcode.Update)
	}
	if !found {
		return none, nil
	}
	p := sqlgen.UpdateNotificationChannelParams{ID: u.id}
	if v := u.in.Name; v != nil {
		p.Name = pgtype.Text{String: *v, Valid: true}
	}
	if !u.in.Description.IsOmitted() {
		p.SetDescription = true
		if v, ok := u.in.Description.Get(); ok {
			p.Description = pgtype.Text{String: v, Valid: true}
		}
	}
	if v := u.in.Enabled; v != nil {
		p.Enabled = pgtype.Bool{Bool: *v, Valid: true}
	}
	secretJSON, err := s.decryptSecret(ctx, cur.Secret)
	if err != nil {
		return none, err
	}
	if u.in.Secret != nil {
		if secretJSON, err = notificationchannel.MergeSecret(errcode.Update, secretJSON, u.in.Secret); err != nil {
			return none, err
		}
		if p.Secret, err = s.encryptSecret(ctx, secretJSON); err != nil {
			return none, err
		}
		p.SetSecret = true
	}
	if u.in.Settings != nil || u.in.Secret != nil {
		settingsJSON := json.RawMessage(cur.Settings.JSON())
		if u.in.Settings != nil {
			settingsJSON = u.in.Settings
		}
		typ := entityext.Name(cur.Type)
		settings, err := s.registry.Validate(errcode.Update, typ, settingsJSON, secretJSON)
		if err != nil {
			return none, err
		}
		if err := notificationchannel.CheckPair(errcode.Update, typ, settings, secretJSON); err != nil {
			return none, err
		}
		if u.in.Settings != nil {
			p.Settings = settings.JSON()
		}
	}
	r, err := s.q.UpdateNotificationChannel(ctx, tx, p)
	if err != nil {
		return none, db.TranslateError(err, notificationchannel.Type(), errcode.Update)
	}
	if !cur.Enabled && r.Enabled {
		given := sqlgen.GiveUpPendingDeliveriesOfChannelParams{ErrorMessage: pgtype.Text{String: channelOffReason, Valid: true}, ChannelID: u.id}
		if _, err := s.q.GiveUpPendingDeliveriesOfChannel(ctx, tx, given); err != nil {
			return none, db.TranslateError(err, notificationchannel.Type(), errcode.Update)
		}
	}
	v := toChannel(r)
	if v.SecretFields, err = notificationchannel.SecretFields(secretJSON); err != nil {
		return none, err
	}
	return row.Updated[notificationchannel.Channel]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a channel. A rule that names the channel is a conflict; the
// foreign key stays as the guard of a rule that is added after the check.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.NotificationChannelID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeNotificationChannel(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, notificationchannel.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{hasRules(p)} }

// hasRules holds while a rule names the channel.
type hasRules struct {
	q  *sqlgen.Queries
	id entity.NotificationChannelID
}

func (c hasRules) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	has, err := c.q.NotificationChannelHasRules(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, notificationchannel.Type(), errcode.Purge)
	}
	return has, nil
}

func (hasRules) Err() error { return notificationchannel.HasRules() }
