package chatconnectionstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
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
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create saves a connection of the acting user. The gate is the UPDATE of the user. A name the
// user has used is a conflict, also when two requests use it at once.
func (s *Store) Create(ctx context.Context, in chatconnection.CreateInput) (chatconnection.ChatConnection, error) {
	// OwnActor refuses a request that acts as another user, with an audit entry.
	u, err := actingUser(ctx, errcode.Create)
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	in, err = in.Validate()
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	// The id is made here: the API key is encrypted with it.
	id, err := uuid.NewV7()
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	return pipeline.Write(ctx, s.env, createWrite{s: s, id: id, user: u, in: in})
}

type createWrite struct {
	s    *Store
	id   uuid.UUID
	user entity.UserID
	in   chatconnection.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: chatconnection.CreateOperation(), ID: w.user.Runtime()}
}

func (w createWrite) AuditDetail() string { return "chat connection " + w.id.String() }

// OwnActor makes the pipeline refuse a request that acts as another user (pipeline.OwnActor).
func (createWrite) OwnActor() {}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (chatconnection.ChatConnection, error) {
	return row.CreateField(ctx, tx, w.user.Runtime(), fieldCreator(w))
}

// fieldCreator is the row.FieldCreator of a chat connection.
type fieldCreator struct {
	s    *Store
	id   uuid.UUID
	user entity.UserID
	in   chatconnection.CreateInput
}

func (fieldCreator) Preconditions() []row.Precondition { return nil }

func (w fieldCreator) InsertField(ctx context.Context, tx pgx.Tx, _ entity.RuntimeID) (chatconnection.ChatConnection, error) {
	var zero chatconnection.ChatConnection
	state, err := w.s.q.LockUserState(ctx, tx, w.user)
	if err != nil {
		return zero, db.TranslateError(err, chatconnection.Type(), errcode.Create)
	}
	if lifecycle.State(state) != lifecycle.StateReady {
		return zero, chatconnection.UserNotReady(errcode.Create)
	}
	params := sqlgen.CreateChatConnectionParams{ID: w.id, UserID: w.user, Name: w.in.Name, BaseUrl: w.in.BaseURL}
	if w.in.APIKey != nil {
		stored, err := w.s.apiKey.EncryptFor(ctx, w.id, string(*w.in.APIKey))
		if err != nil {
			return zero, fmt.Errorf("encrypt the API key: %w", err)
		}
		params.ApiKey = pgtype.Text{String: stored, Valid: true}
	}
	if w.in.Model != nil {
		params.Model = pgtype.Text{String: *w.in.Model, Valid: true}
	}
	got, err := w.s.q.CreateChatConnection(ctx, tx, params)
	if db.UniqueViolated(err) {
		return zero, chatconnection.NameTaken(errcode.Create)
	}
	if err != nil {
		return zero, db.TranslateError(err, chatconnection.Type(), errcode.Create)
	}
	return connectionOf(sqlgen.GetChatConnectionRow(got)), nil
}
