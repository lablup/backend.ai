package loginstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// challengeRow is the columns of a challenge the queries return.
type challengeRow struct {
	ID       uuid.UUID
	Provider entity.AuthProviderID
	User     *entity.UserID
	Status   string
	Carry    pgtype.Text
}

// stepCarry is what the carry of a challenge holds: what the IdP gave the login, the external
// account a link_required step waits to link, and the carry of the step (the TOTP key of a setup
// step, or the state of an input_required step).
type stepCarry struct {
	login.ExternalSession
	Link  *login.PendingLink `json:"link,omitempty"`
	Carry []byte             `json:"carry,omitempty"`
}

// challengeOf makes the Challenge of a row, with its carry decrypted for the row.
func (s *Store) challengeOf(ctx context.Context, row challengeRow) (login.Challenge, error) {
	ch := login.Challenge{Status: login.Status(row.Status), ProviderID: row.Provider, UserID: row.User}
	plain, err := s.openCarry(ctx, row.ID, row.Carry)
	if err != nil || plain == nil {
		return ch, err
	}
	var carry stepCarry
	if err := json.Unmarshal(plain, &carry); err != nil {
		return login.Challenge{}, fmt.Errorf("read the carry of a challenge: %w", err)
	}
	ch.External, ch.Link, ch.Carry = carry.ExternalSession, carry.Link, carry.Carry
	return ch, nil
}

// openCarry decrypts the carry of the challenge row id. It is nil for a row with none.
func (s *Store) openCarry(ctx context.Context, id uuid.UUID, carry pgtype.Text) ([]byte, error) {
	if !carry.Valid {
		return nil, nil
	}
	plain, err := s.carry.DecryptFor(ctx, id, carry.String)
	if err != nil {
		return nil, fmt.Errorf("decrypt the carry of a challenge: %w", err)
	}
	return []byte(plain), nil
}

// sealCarry encrypts the carry for the challenge row id. A nil carry is NULL.
func (s *Store) sealCarry(ctx context.Context, id uuid.UUID, carry []byte) (pgtype.Text, error) {
	if carry == nil {
		return pgtype.Text{}, nil
	}
	enc, err := s.carry.EncryptFor(ctx, id, string(carry))
	if err != nil {
		return pgtype.Text{}, fmt.Errorf("encrypt the carry of a challenge: %w", err)
	}
	return pgtype.Text{String: enc, Valid: true}, nil
}

// carryOf is the carry of a step. Nil for a step that holds nothing.
func carryOf(e login.ExternalSession, link *login.PendingLink, carry []byte) ([]byte, error) {
	if e == (login.ExternalSession{}) && link == nil && carry == nil {
		return nil, nil
	}
	return json.Marshal(stepCarry{ExternalSession: e, Link: link, Carry: carry})
}
