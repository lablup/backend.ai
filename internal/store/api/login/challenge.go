package loginstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
)

func challengeOf(provider entity.AuthProviderID, user *entity.UserID, status string) login.Challenge {
	return login.Challenge{Status: login.Status(status), ProviderID: provider, UserID: user}
}

// challengeWithCarry is challengeOf with the carry of the row decrypted.
func (s *Store) challengeWithCarry(ctx context.Context, id uuid.UUID, c login.Challenge, carry pgtype.Text) (login.Challenge, error) {
	if carry.Valid {
		plain, err := s.carry.DecryptFor(ctx, id, carry.String)
		if err != nil {
			return login.Challenge{}, err
		}
		c.Carry = plain
	}
	return c, nil
}
