package recipe

import (
	"fmt"
	"unicode/utf8"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// UpdateInput is the input of an update: the name and the description. A nil name and an
// omitted description stay as they are; a null description is cleared.
type UpdateInput struct {
	Name        *string
	Description patch.Value[string]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name == nil && in.Description.IsOmitted() }

// Validate checks the name.
func (in UpdateInput) Validate() error {
	if in.Name == nil {
		return nil
	}
	if n := utf8.RuneCountInString(*in.Name); n < 1 || n > maxNameLength {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("name has %d characters, outside 1 to %d", n, maxNameLength))
	}
	return nil
}

// UpdateItem is one recipe of a partial bulk update.
type UpdateItem struct {
	ID    recipeentity.RecipeID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() recipeentity.RecipeID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// NameTaken is the conflict of a write that gives a recipe the name of another of its scope.
func NameTaken(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the scope has a recipe of the name")
}

// PurgeNotDeleted is the conflict of a purge of a recipe that is not deleted.
func PurgeNotDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("only a deleted recipe is purged")
}
