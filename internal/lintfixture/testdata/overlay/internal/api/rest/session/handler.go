package session

import (
	_ "net/http"

	_ "github.com/jackc/pgx/v5" // want:depguard

	_ "github.com/lablup/backend.ai/internal/api/problem"
	_ "github.com/lablup/backend.ai/internal/api/rest/user/gen"
	_ "github.com/lablup/backend.ai/internal/domain/session"
	_ "github.com/lablup/backend.ai/internal/service/user"   // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres" // want:depguard
)
