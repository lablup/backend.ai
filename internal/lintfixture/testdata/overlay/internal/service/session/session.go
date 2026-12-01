package session

import (
	_ "database/sql" // want:depguard
	_ "net/http"     // want:depguard

	_ "github.com/jackc/pgx/v5" // want:depguard

	_ "github.com/lablup/backend.ai/internal/api/problem" // want:depguard
	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/service/audit"
	_ "github.com/lablup/backend.ai/internal/service/authz"
	_ "github.com/lablup/backend.ai/internal/service/user"   // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres" // want:depguard
)
