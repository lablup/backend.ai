package rbacstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/rbac/internal/sqlgen"
)

// GlobalType is the entity type of the global singletons.
const GlobalType entity.Type = "global"

// LoadGlobalID reads the id of the `global` singleton: the row of global_entities that
// has a node. A missing row or node is an error, so the manager does not start without
// them; the 0005 migration creates both.
func LoadGlobalID(ctx context.Context, db sqlgen.DBTX) (entity.RuntimeID, error) {
	id, found, err := postgres.Optional(sqlgen.New().SelectGlobalEntityID(ctx, db))
	if err != nil {
		return entity.RuntimeID{}, fmt.Errorf("read the global entity id: %w", err)
	}
	if !found {
		return entity.RuntimeID{}, errors.New("the global entity or its node does not exist; apply the migrations")
	}
	return entity.RuntimeID{Type: GlobalType, UUID: id}, nil
}
