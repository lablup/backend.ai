// Package globalsettingsapi holds the operations of the global values the REST handler and the
// GraphQL resolver call.
package globalsettingsapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/globalsettings"
)

// Ops are the operations of the global values the API calls.
type Ops interface {
	// Read returns the global values to any signed-in user.
	Read(ctx context.Context) (globalsettings.Settings, error)
	// Update changes the values sent and returns the global values. It needs a superadmin.
	Update(ctx context.Context, in globalsettings.UpdateInput) (globalsettings.Settings, error)
}
