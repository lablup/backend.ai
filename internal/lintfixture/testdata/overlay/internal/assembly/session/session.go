package session

import (
	_ "github.com/lablup/backend.ai/internal/api/rest/user"
	_ "github.com/lablup/backend.ai/internal/assembly/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/reconcile/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/runtime/fake"   // want:depguard
	_ "github.com/lablup/backend.ai/internal/service/user"
	_ "github.com/lablup/backend.ai/internal/store/postgres/service/user"
)
