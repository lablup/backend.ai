package session

import (
	_ "database/sql" // want:depguard

	_ "github.com/jackc/pgx/v5" // want:depguard

	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/runtime/fake"                  // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/reconcile/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/sql/gen"        // want:depguard
)
