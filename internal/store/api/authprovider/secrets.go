package authproviderstore

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// validate checks the settings and the secret against the kind. An instance of a kind that has
// secret fields is checked with an empty secret when it has none, so a field the kind requires
// (the signing secret of webhook) cannot be left out.
func (s *Store) validate(op errcode.Operation, kind entityext.Name, settings, secret json.RawMessage) (entityext.Settings, error) {
	if secret == nil && s.hasSecret(kind) {
		secret = json.RawMessage(`{}`)
	}
	validated, err := s.kinds.Validate(op, kind, settings, secret)
	if err != nil {
		return entityext.Settings{}, err
	}
	if err := authprovider.CheckPair(op, kind, validated, secret); err != nil {
		return entityext.Settings{}, err
	}
	return validated, nil
}

// hasSecret reports whether the kind takes a secret.
func (s *Store) hasSecret(kind entityext.Name) bool {
	for _, d := range s.kinds.List(true) {
		if d.Name == kind {
			return len(d.SecretFields) > 0
		}
	}
	return false
}
