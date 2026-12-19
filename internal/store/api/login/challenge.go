package loginstore

import (
	"context"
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

// challengeOf makes the Challenge of a row, with its carry decrypted for the row.
func (s *Store) challengeOf(ctx context.Context, row challengeRow) (login.Challenge, error) {
	ch := login.Challenge{Status: login.Status(row.Status), ProviderID: row.Provider, UserID: row.User}
	if row.Carry.Valid {
		plain, err := s.carry.DecryptFor(ctx, row.ID, row.Carry.String)
		if err != nil {
			return login.Challenge{}, fmt.Errorf("decrypt the carry of the challenge: %w", err)
		}
		ch.Carry = []byte(plain)
	}
	return ch, nil
}

// storedCarry is the stored form of a carry for the row id. No carry is NULL.
func (s *Store) storedCarry(ctx context.Context, id uuid.UUID, carry []byte) (pgtype.Text, error) {
	if carry == nil {
		return pgtype.Text{}, nil
	}
	enc, err := s.carry.EncryptFor(ctx, id, string(carry))
	if err != nil {
		return pgtype.Text{}, fmt.Errorf("encrypt the carry of the challenge: %w", err)
	}
	return pgtype.Text{String: enc, Valid: true}, nil
}
