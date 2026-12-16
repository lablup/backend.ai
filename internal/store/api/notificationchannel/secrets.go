package notificationchannelstore

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"
)

// encryptSecret returns the stored form of a secret, NULL for none.
func (s *Store) encryptSecret(ctx context.Context, raw json.RawMessage) (pgtype.Text, error) {
	if raw == nil {
		return pgtype.Text{}, nil
	}
	enc, err := s.secret.Encrypt(ctx, string(raw))
	if err != nil {
		return pgtype.Text{}, err
	}
	return pgtype.Text{String: enc, Valid: true}, nil
}

// decryptSecret returns the JSON object of a stored secret, nil for none.
func (s *Store) decryptSecret(ctx context.Context, stored pgtype.Text) (json.RawMessage, error) {
	if !stored.Valid {
		return nil, nil
	}
	plain, err := s.secret.Decrypt(ctx, stored.String)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(plain), nil
}
