package recipeapi

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// The conversions between a create request and the values of the deployment itself in the
// settings of a recipe. A deployment and a model deployment use the same ones.

// writtenDeploymentValues is what a create request writes of the deployment itself. It writes no
// ingress frontends: a list of the request replaces that of the recipe as a whole.
func writtenDeploymentValues(in deployment.CreateInput) recipe.DeploymentValues {
	return recipe.DeploymentValues{
		Tags: in.Tags, ReplicaCount: in.ReplicaCount, Strategy: in.Strategy,
		StrategySettings: written(in.StrategySettings), RevisionHistoryLimit: in.RevisionHistoryLimit,
	}
}

// startedCreate is the create of the settled values of a deployment: the project, the name,
// the ingress frontends and the agents are those of the request in. A request with a list has no
// ingress frontends in v. The caller fills the resource group,
// the recipe it started from and the revision (StartedRevision).
func startedCreate(in deployment.CreateInput, v recipe.DeploymentValues) deployment.CreateInput {
	return deployment.CreateInput{
		ProjectID: in.ProjectID, Name: in.Name, Frontends: in.Frontends, AgentIDs: in.AgentIDs,
		Tags: v.Tags, RecipeFrontends: recipeFrontends(v), ReplicaCount: v.ReplicaCount, Strategy: v.Strategy,
		StrategySettings: json.RawMessage(v.StrategySettings), RevisionHistoryLimit: v.RevisionHistoryLimit,
	}
}

// recipeFrontends is the list of the recipe as a create takes it, nil when not written.
func recipeFrontends(v recipe.DeploymentValues) []deployment.ComponentFrontend {
	items := v.Frontends()
	if items == nil {
		return nil
	}
	out := make([]deployment.ComponentFrontend, len(items))
	for i, f := range items {
		out[i] = deployment.ComponentFrontend(f)
	}
	return out
}
