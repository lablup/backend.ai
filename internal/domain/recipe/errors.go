package recipe

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// entityType is the entity type of a recipe in an error code.
const entityType entity.Type = "recipe"

func invalid(msg string) error {
	return errcode.NewEntity(entityType, errcode.Create, errcode.InvalidInput).WithMsg(msg)
}
