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
	RevisionID recipeentity.RevisionID
	// ConfigurationIDs are the ids of the configurations by their names.
	ConfigurationIDs map[string]recipeentity.ConfigurationID
	Suggestions
}

// inputName is the name of the input a path of Merge names.
func inputName(path string) string { return strings.TrimPrefix(path, "inputs.") }
