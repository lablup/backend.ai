package session

import (
	_ "github.com/jackc/pgx/v5"

	_ "github.com/lablup/backend.ai/internal/api/problem" // want:depguard
	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/service/user"                  // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/reconcile/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/schema"
	_ "github.com/lablup/backend.ai/internal/store/postgres/search"
)
