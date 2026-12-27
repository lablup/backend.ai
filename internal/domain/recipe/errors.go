package recipe

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// entityType is the entity type of a recipe in an error code.
const entityType entity.Type = "recipe"

// invalid is invalidAt of a create, which also a start from a recipe reports.
func invalid(msg string) error { return invalidAt(errcode.Create, msg) }

// invalidAt is the refusal of an input by the operation op.
func invalidAt(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entityType, op, errcode.InvalidInput).WithMsg(msg)
}
