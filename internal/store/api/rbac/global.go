package rbacstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/rbac/internal/sqlgen"
)

// GlobalType is the entity type of the global singletons.
const GlobalType entity.Type = "global"

// Singletons are the ids of the global singletons: Global, the scope every entity is
// created in, and Public, the scope of the operations open beyond the scopes of a user.
// Both are decided as a scope.
type Singletons struct {
	Global entity.RuntimeID
	Public entity.RuntimeID
}

// LoadSingletons reads the `global` and `public` rows of global_entities that have a
// node. A missing row or node is an error, so the manager does not start without them;
// the 0005 migration creates both.
func LoadSingletons(ctx context.Context, conn sqlgen.DBTX) (Singletons, error) {
	rows, err := sqlgen.New().SelectSingletonIDs(ctx, conn)
	if err != nil {
		return Singletons{}, fmt.Errorf("read the global singleton ids: %w", err)
	}
	var s Singletons
	for _, r := range rows {
		id := entity.RuntimeID{Type: GlobalType, UUID: r.ID}
		switch r.Name {
		case "global":
			s.Global = id
		case "public":
			s.Public = id
		}
	}
	if s.Global.UUID == uuid.Nil || s.Public.UUID == uuid.Nil {
		return Singletons{}, errors.New("the global or public singleton or its node does not exist; apply the migrations")
	}
	return s, nil
}
