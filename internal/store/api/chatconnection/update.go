package chatconnectionstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/chatconnection/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Update changes a connection of the acting user. The gate is the UPDATE of the user. The
// connection of another user is answered as one that does not exist, to a superadmin too. A
// change of the address that keeps a saved API key is InvalidInput and changes nothing
// (chatconnection.UpdateInput.CheckAddress). A name the user has used is a conflict, and so is
// a user that is not ready. An input that changes no field returns the connection as it is.
func (s *Store) Update(ctx context.Context, id chatconnection.ID, in chatconnection.UpdateInput) (chatconnection.ChatConnection, error) {
	u, err := actingUser(ctx, errcode.Update)
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	in, err = in.Validate()
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	return pipeline.Write(ctx, s.env, updateWrite{ownedRow: ownedRow{s: s, id: id, user: u}, in: in})
}

// Purge deletes a connection of the acting user and returns it as it was. The gate and the
// failures are those of Update.
func (s *Store) Purge(ctx context.Context, id chatconnection.ID) (chatconnection.ChatConnection, error) {
	u, err := actingUser(ctx, errcode.Purge)
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	return pipeline.Write(ctx, s.env, purgeWrite{ownedRow{s: s, id: id, user: u}})
}

// ownedRow is what the writes on one connection of the acting user share.
type ownedRow struct {
	s    *Store
	id   chatconnection.ID
	user entity.UserID
}

// OwnActor makes the pipeline refuse a request that acts as another user (pipeline.OwnActor).
func (ownedRow) OwnActor() {}

func (w ownedRow) AuditDetail() string { return "chat connection " + w.id.String() }

// owners is the user of the row, or NotFound for an id of no row. The operations are SelfOnly, so
// the gate refuses the row of another user, with its user in the audit entry, before a lock is
// taken. A superadmin passes the gate and the body, which reads the rows of the acting user
// only, answers NotFound. The reveal is also OwnRowsOnly, which refuses the superadmin and the
// id of no row in the gate.
func (w ownedRow) owners(ctx context.Context, tx pgx.Tx, op errcode.Operation) ([]entity.RuntimeID, error) {
	row, found, err := db.Optional(w.s.q.GetChatConnection(ctx, tx, w.id.UUID()))
	if err != nil {
		return nil, db.TranslateError(err, chatconnection.Type(), op)
	}
	if !found {
		return nil, errcode.NewEntity(chatconnection.Type(), op, errcode.NotFound)
	}
	return []entity.RuntimeID{row.UserID.Runtime()}, nil
}

// userReady locks the user and fails when it is not ready. The user is locked before the
// connection, the order of the cascade of a purge of the user.
func (w ownedRow) userReady(ctx context.Context, tx pgx.Tx, op errcode.Operation) error {
	state, err := w.s.q.LockUserState(ctx, tx, w.user)
	if err != nil {
		return db.TranslateError(err, chatconnection.Type(), op)
	}
	if lifecycle.State(state) != lifecycle.StateReady {
		return chatconnection.UserNotReady(op)
	}
	return nil
}

type updateWrite struct {
	ownedRow
	in chatconnection.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: chatconnection.UpdateOperation()}
}

func (w updateWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.owners(ctx, tx, errcode.Update)
}

// Write holds the lock of the row from the read of the address rule to the update, so a
// concurrent change cannot put a key on the row between the two.
func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (chatconnection.ChatConnection, error) {
	var zero chatconnection.ChatConnection
	if err := w.userReady(ctx, tx, errcode.Update); err != nil {
		return zero, err
	}
	locked, found, err := db.Optional(w.s.q.LockChatConnection(ctx, tx, sqlgen.LockChatConnectionParams{ID: w.id.UUID(), UserID: w.user}))
	if err != nil {
		return zero, db.TranslateError(err, chatconnection.Type(), errcode.Update)
	}
	if !found {
		return zero, errcode.NewEntity(chatconnection.Type(), errcode.Update, errcode.NotFound)
	}
	cur := connectionOf(sqlgen.GetChatConnectionRow(locked))
	if w.in.IsEmpty() {
		return cur, nil
	}
	if err := w.in.CheckAddress(cur); err != nil {
		return zero, err
	}
	params, err := w.params(ctx, cur)
	if err != nil {
		return zero, err
	}
	got, err := w.s.q.UpdateChatConnection(ctx, tx, params)
	if db.UniqueViolated(err) {
		return zero, chatconnection.NameTaken(errcode.Update)
	}
	if err != nil {
		return zero, db.TranslateError(err, chatconnection.Type(), errcode.Update)
	}
	return connectionOf(sqlgen.GetChatConnectionRow(got)), nil
}

// params are the values of the row after the change of cur.
func (w updateWrite) params(ctx context.Context, cur chatconnection.ChatConnection) (sqlgen.UpdateChatConnectionParams, error) {
	p := sqlgen.UpdateChatConnectionParams{ID: w.id.UUID(), UserID: w.user, Name: cur.Name, BaseUrl: cur.BaseURL}
	if w.in.Name != nil {
		p.Name = *w.in.Name
	}
	if w.in.BaseURL != nil {
		p.BaseUrl = *w.in.BaseURL
	}
	model := cur.Model
	if !w.in.Model.IsOmitted() {
		model = nil
		if m, ok := w.in.Model.Get(); ok {
			model = &m
		}
	}
	if model != nil {
		p.Model = pgtype.Text{String: *model, Valid: true}
	}
	p.SetApiKey = !w.in.APIKey.IsOmitted()
	if key, ok := w.in.APIKey.Get(); ok {
		stored, err := w.s.apiKey.EncryptFor(ctx, w.id.UUID(), string(*key))
		if err != nil {
			return p, fmt.Errorf("encrypt the API key: %w", err)
		}
		p.ApiKey = pgtype.Text{String: stored, Valid: true}
	}
	return p, nil
}

type purgeWrite struct{ ownedRow }

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: chatconnection.PurgeOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.owners(ctx, tx, errcode.Purge)
}

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (chatconnection.ChatConnection, error) {
	var zero chatconnection.ChatConnection
	if err := w.userReady(ctx, tx, errcode.Purge); err != nil {
		return zero, err
	}
	got, found, err := db.Optional(w.s.q.PurgeChatConnection(ctx, tx, sqlgen.PurgeChatConnectionParams{ID: w.id.UUID(), UserID: w.user}))
	if err != nil {
		return zero, db.TranslateError(err, chatconnection.Type(), errcode.Purge)
	}
	if !found {
		return zero, errcode.NewEntity(chatconnection.Type(), errcode.Purge, errcode.NotFound)
	}
	return connectionOf(sqlgen.GetChatConnectionRow(got)), nil
}
