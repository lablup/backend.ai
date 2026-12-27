// Package recipe holds the kind and the ID type of a recipe, and those of its field rows.
package recipe

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a recipe: the saved settings a session, a deployment or a model
// deployment starts from (BEP-1106).
type Kind struct{}

// Type returns "recipe".
func (Kind) Type() entity.Type { return "recipe" }

// RecipeID identifies a recipe.
type RecipeID = entity.ID[Kind]

// RevisionKind is the field kind of a row of recipe_revisions. The owner of a row is its recipe.
type RevisionKind struct{}

// FieldType returns "recipe_revision".
func (RevisionKind) FieldType() entity.Type { return "recipe_revision" }

// RevisionID identifies a revision.
type RevisionID = entity.FieldID[RevisionKind]

// ConfigurationKind is the field kind of a row of recipe_configurations.
type ConfigurationKind struct{}

// FieldType returns "recipe_configuration".
func (ConfigurationKind) FieldType() entity.Type { return "recipe_configuration" }

// ConfigurationID identifies a run configuration.
type ConfigurationID = entity.FieldID[ConfigurationKind]

// DeviceSupportKind is the field kind of a row of recipe_device_supports.
type DeviceSupportKind struct{}

// FieldType returns "recipe_device_support".
func (DeviceSupportKind) FieldType() entity.Type { return "recipe_device_support" }

// DeviceSupportID identifies a device support.
type DeviceSupportID = entity.FieldID[DeviceSupportKind]
