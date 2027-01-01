package chatconnectionapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
)

// Revealer returns the stored API key of a connection.
type Revealer interface {
	// RevealAPIKey returns the key to the owner of the connection, nil when none is stored.
	RevealAPIKey(ctx context.Context, id chatconnection.ID) (*chatconnection.APIKey, error)
}
