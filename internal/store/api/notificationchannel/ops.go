package notificationchannelstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a channel with its permission graph node in the global scope. The gate is the
// global CREATE. The type must be an enabled entity extension, the settings and the secret
// must fit it, and the secret is stored encrypted.
func (s *Store) Create(ctx context.Context, in notificationchannel.CreateInput) (notificationchannel.Channel, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the channel it made.
type createWrite struct {
	s  *Store
	in notificationchannel.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: notificationchannel.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (notificationchannel.Channel, error) {
	s, in := w.s, w.in
	if err := in.Validate(); err != nil {
		return notificationchannel.Channel{}, err
	}
	name, err := entityext.ParseName(in.Type)
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	if err := s.registry.CheckChange(nil, name, in.Secret != nil); err != nil {
		return notificationchannel.Channel{}, err
	}
	secretJSON := in.Secret
	if secretJSON != nil {
		if secretJSON, err = notificationchannel.MergeSecret(errcode.Create, nil, in.Secret); err != nil {
			return notificationchannel.Channel{}, err
		}
	}
	settings, err := s.registry.Validate(errcode.Create, name, in.Settings, secretJSON)
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	if err := notificationchannel.CheckPair(errcode.Create, name, settings, secretJSON); err != nil {
		return notificationchannel.Channel{}, err
	}
	stored, err := s.encryptSecret(ctx, secretJSON)
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	created, err := row.Create(ctx, s.graph, tx, createSpec{s: s, in: in, settings: settings, secret: stored, actor: actorOf(ctx)})
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	created.SecretFields, err = notificationchannel.SecretFields(secretJSON)
	return created, err
}

func (createWrite) AuditTargets(v notificationchannel.Channel) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a channel, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.NotificationChannelID) (notificationchannel.Channel, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each channel of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.NotificationChannelID) (query.Partial[entity.NotificationChannelID, notificationchannel.Channel], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays and a description sent as
// null is cleared. The settings replace the old ones whole. A key of the secret that is sent
// replaces the key, one sent as null is removed and one left out stays.
func (s *Store) Update(ctx context.Context, id entity.NotificationChannelID, in notificationchannel.UpdateInput) (notificationchannel.Channel, error) {
	return standard.Update(ctx, s.std, s.rows, notificationchannel.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each channel of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []notificationchannel.UpdateItem) (query.Partial[entity.NotificationChannelID, notificationchannel.Channel], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// channel that a rule uses is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.NotificationChannelID) (notificationchannel.Channel, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each channel of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.NotificationChannelID) (query.Partial[entity.NotificationChannelID, notificationchannel.Channel], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
