package recipe

import (
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxSuggestionReplicas is the number of replicas a suggestion request names at most.
const MaxSuggestionReplicas = 100

// SuggestOperation is the READ of the recipe whose suggestions are computed.
func SuggestOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "suggest_recipe", errcode.Read)}
}

// SuggestInput is what the suggestions of a recipe are asked for: a project, or a deployment a
// revision is added to.
type SuggestInput struct {
	RecipeID recipeentity.RecipeID
	// RevisionID is the current revision when nil.
	RevisionID   *recipeentity.RevisionID
	ProjectID    *entity.ProjectID
	DeploymentID *entity.DeploymentID
	// Replicas is that of the deployment or the settings when nil.
	Replicas *int32
}

// Check checks what the input alone shows.
func (in SuggestInput) Check() error {
	fail := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Read, errcode.InvalidInput).WithMsg(msg)
	}
	if (in.ProjectID == nil) == (in.DeploymentID == nil) {
		return fail("a request names a project or a deployment")
	}
	if n := in.Replicas; n != nil && (*n < 1 || *n > MaxSuggestionReplicas) {
		return fail(fmt.Sprintf("replicas is 1 to %d", MaxSuggestionReplicas))
	}
	return nil
}

// SuggestResult is the suggestions of one revision.
type SuggestResult struct {
	Revision SavedRevision
	Suggestions
	// GPUKernels and Refused are what a start needs and the suggestion API does not tell.
	// GPUKernels tells which kernel groups of a configuration in a resource group ask for a GPU,
	// with what the session profiles of the group fill in, in the order of the kernel groups; one
	// entry for settings with none. Its key names no device model.
	GPUKernels map[Combination][]bool
	// Refused are the configurations that are neither suggested nor excluded.
	Refused []Refusal
}

// Refusal is why a resource group does not take a configuration. The zero resource group is a
// configuration no group takes.
type Refusal struct {
	ResourceGroupID entity.ResourceGroupID
	Configuration   string
	Reason          string
}

// inputName is the name of the input a path of Merge names.
func inputName(path string) string { return strings.TrimPrefix(path, "inputs.") }
