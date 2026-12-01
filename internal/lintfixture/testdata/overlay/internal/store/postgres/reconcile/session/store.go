package session

import (
	_ "github.com/jackc/pgx/v5"

	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/reconcile/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/schema"
	_ "github.com/lablup/backend.ai/internal/store/postgres/search"       // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/service/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres/sql/gen"
)
