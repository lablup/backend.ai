// Package modeldeployment holds the kind and the ID type of a model deployment.
package modeldeployment

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a deployment. A model deployment is the deployment of the same id,
// and the permission of that deployment decides it (BEP-1092).
type Kind = entity.DeploymentKind

// ModelDeploymentID identifies a model deployment.
type ModelDeploymentID = entity.DeploymentID
