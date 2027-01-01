package chatconnectionstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/chatconnection/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// RevealAPIKey returns the API key of a connection of the acting user, nil when none is stored,
// as a pipeline.Write so that it is recorded. The request is authenticated by a login session and
// does not act as another user. The connection of another user and an id of no row are the same
// Forbidden, to a superadmin too.
func (s *Store) RevealAPIKey(ctx context.Context, id chatconnection.ID) (*chatconnection.APIKey, error) {
	return pipeline.Write(ctx, s.env, revealWrite{s: s, id: id})
}

type revealWrite struct {
	s  *Store
	id chatconnection.ID
}

func (revealWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: chatconnection.RevealAPIKeyOperation()}
}

func (w revealWrite) AuditDetail() string { return "chat connection " + w.id.String() }

// OwnActor makes the pipeline refuse a request that acts as another user (pipeline.OwnActor).
func (revealWrite) OwnActor() {}

// LoginSessionOnly makes the pipeline refuse a token (pipeline.LoginSessionOnly).
func (revealWrite) LoginSessionOnly() {}

// OwnRowsOnly makes the pipeline refuse every user but the owner (pipeline.OwnRowsOnly).
func (revealWrite) OwnRowsOnly() {}

// FieldOwners returns the user of the row, else NotFound.
func (w revealWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	row, err := w.s.q.GetChatConnection(ctx, tx, w.id.UUID())
	if err != nil {
		return nil, db.TranslateError(err, chatconnection.Type(), errcode.Read)
	}
	return []entity.RuntimeID{row.UserID.Runtime()}, nil
}

// Write reads and decrypts the key. An error holds neither the key nor the stored value.
func (w revealWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (*chatconnection.APIKey, error) {
	user, err := actingUser(ctx, errcode.Read)
	if err != nil {
		return nil, err
	}
	stored, err := w.s.q.GetChatConnectionAPIKey(ctx, tx, sqlgen.GetChatConnectionAPIKeyParams{ID: w.id.UUID(), UserID: user})
	if err != nil {
		return nil, db.TranslateError(err, chatconnection.Type(), errcode.Read)
	}
	if !stored.Valid {
		return nil, nil
	}
	plain, err := w.s.apiKey.DecryptFor(ctx, w.id.UUID(), stored.String)
	if err != nil {
		return nil, fmt.Errorf("decrypt the API key: %w", err)
	}
	key := chatconnection.APIKey(plain)
	return &key, nil
}
