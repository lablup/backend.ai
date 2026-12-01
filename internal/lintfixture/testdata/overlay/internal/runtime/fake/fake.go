package fake

import (
	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/reconcile/user" // want:depguard
)
