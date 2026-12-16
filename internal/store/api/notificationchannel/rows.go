package notificationchannelstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/notificationchannel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// channelRows is the notification_channels table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate, standard.Searchable and standard.Filler.
// The table has no state, so it has no soft delete, restore or purge request.
type channelRows struct {
	s *Store
}

func (channelRows) Type() entity.Type { return notificationchannel.Type() }

func (channelRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               notificationchannel.GetOperation(),
		Update:            notificationchannel.UpdateOperation(),
		Purge:             notificationchannel.PurgeOperation(),
		BulkGet:           notificationchannel.BulkGetOperation(),
		PartialBulkUpdate: notificationchannel.PartialBulkUpdateOperation(),
		PartialBulkPurge:  notificationchannel.PartialBulkPurgeOperation(),
	}
}

func (channelRows) ValidateIDs(op errcode.Operation, ids []entity.NotificationChannelID) error {
	return notificationchannel.ValidateBulkIDs(op, ids)
}

// withFields sets the names of the secret fields of a row.
func (r channelRows) withFields(ctx context.Context, got sqlgen.NotificationChannel) (notificationchannel.Channel, error) {
	v := toChannel(got)
	plain, err := r.s.decryptSecret(ctx, got.Secret)
	if err != nil {
		return notificationchannel.Channel{}, err
	}
	v.SecretFields, err = notificationchannel.SecretFields(plain)
	return v, err
}

func (r channelRows) Read(ctx context.Context, tx pgx.Tx, id entity.NotificationChannelID, op errcode.Operation) (notificationchannel.Channel, error) {
	got, err := r.s.q.GetNotificationChannel(ctx, tx, id)
	if err != nil {
		return notificationchannel.Channel{}, db.TranslateError(err, notificationchannel.Type(), op)
	}
	return r.withFields(ctx, got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r channelRows) Lock(ctx context.Context, tx pgx.Tx, id entity.NotificationChannelID, op errcode.Operation) (notificationchannel.Channel, error) {
	got, err := r.s.q.LockNotificationChannel(ctx, tx, id)
	if err != nil {
		return notificationchannel.Channel{}, db.TranslateError(err, notificationchannel.Type(), op)
	}
	return r.withFields(ctx, sqlgen.NotificationChannel(got))
}

func (r channelRows) PurgeRow(id entity.NotificationChannelID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (channelRows) Updatable(notificationchannel.Channel) error { return nil }

func (r channelRows) UpdateRow(id entity.NotificationChannelID, in notificationchannel.UpdateInput) row.Updater[notificationchannel.Channel] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (channelRows) SearchOp() rbac.GlobalOp { return notificationchannel.SearchOperation() }

func (r channelRows) Searcher() *search.Searcher[notificationchannel.Channel] { return r.s.searcher }

func (r channelRows) SearchQuery(in notificationchannel.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: channelColumns(), Skip: in.Skip}, nil
}

// Fill sets the names of the secret fields of the channels of a page, with one statement for
// all of them. The secret is read to be decrypted here and goes no further, so each page costs
// one decryption per channel that has a secret.
func (r channelRows) Fill(ctx context.Context, tx pgx.Tx, items []notificationchannel.Channel) error {
	ids := make([]uuid.UUID, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
	}
	rows, err := r.s.q.ListNotificationChannelSecrets(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, notificationchannel.Type(), errcode.Search)
	}
	fields := make(map[entity.NotificationChannelID][]string, len(rows))
	for _, sr := range rows {
		plain, err := r.s.decryptSecret(ctx, sr.Secret)
		if err != nil {
			return err
		}
		if fields[sr.ID], err = notificationchannel.SecretFields(plain); err != nil {
			return err
		}
	}
	for i := range items {
		if f, ok := fields[items[i].ID]; ok {
			items[i].SecretFields = f
		}
	}
	return nil
}
