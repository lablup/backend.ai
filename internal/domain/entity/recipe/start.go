package recipe

import (
	"encoding/json/jsontext"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Request is the recipe a create request starts from (BEP-1106). The resource group is that of
// the create itself. A nil value is chosen by the server.
type Request struct {
	RecipeID RecipeID
	// RevisionID is the current revision when nil.
	RevisionID      *RevisionID
	ConfigurationID *ConfigurationID
	DeviceModelID   *devicemodelentity.DeviceModelID
	// Inputs are the JSON values of the user, by input name.
	Inputs map[string]jsontext.Value
}

// Start is the recipe a create was settled from: what the workload keeps, and the recipe, whose
// READ the create asks and whose row it holds.
type Start struct {
	RecipeID RecipeID
	Source   Source
}
