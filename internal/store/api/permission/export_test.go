package permissionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/permission/internal/sqlgen"
)

// HeldBits exposes the held-permission query to the tests.
func HeldBits(ctx context.Context, s *Store, pool *pgxpool.Pool, arg HeldArg) (int32, error) {
	return s.q.HeldPermissionBits(ctx, pool, sqlgen.HeldPermissionBitsParams{ScopeType: arg.ScopeType, ScopeID: arg.ScopeID, UserID: arg.UserID, EntityType: arg.EntityType})
}

// HeldArg is the argument of HeldBits.
type HeldArg struct {
	ScopeType  string
	ScopeID    uuid.UUID
	UserID     entity.UserID
	EntityType string
}
