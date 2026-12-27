package recipe

import "encoding/json/jsontext"

// Request is the recipe a create request starts from (BEP-1106). The resource group and the
// device model are fields of the create itself. A nil value is chosen by the server.
type Request struct {
	RecipeID RecipeID
	// RevisionID is the current revision when nil.
	RevisionID      *RevisionID
	ConfigurationID *ConfigurationID
	// Inputs are the JSON values of the user, by input name.
	Inputs map[string]jsontext.Value
}

// Start is the recipe a create was settled from: what the workload keeps, and the recipe, whose
// READ the create asks and whose row it holds.
type Start struct {
	RecipeID RecipeID
	Source   Source
}
