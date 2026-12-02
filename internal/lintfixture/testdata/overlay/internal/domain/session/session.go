package session

import (
	_ "database/sql" // want:depguard
	_ "net/http"     // want:depguard
	_ "net/url"

	_ "github.com/google/uuid"
	_ "github.com/jackc/pgx/v5" // want:depguard

	_ "github.com/lablup/backend.ai/internal/api/problem" // want:depguard
	_ "github.com/lablup/backend.ai/internal/domain/entity"
	_ "github.com/lablup/backend.ai/internal/domain/errcode"
	_ "github.com/lablup/backend.ai/internal/domain/user"    // want:depguard
	_ "github.com/lablup/backend.ai/internal/service/rbac"   // want:depguard
	_ "github.com/lablup/backend.ai/internal/store/postgres" // want:depguard
)
