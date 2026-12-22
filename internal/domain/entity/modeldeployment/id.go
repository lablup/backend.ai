// Package modeldeployment holds the kind and the ID type of a model deployment.
package modeldeployment

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a model deployment. A model deployment owns the deployment of the
// same id, and the permission of that deployment is the one of the model deployment (BEP-1104).
type Kind struct{}

// Type returns "model_deployment".
func (Kind) Type() entity.Type { return "model_deployment" }

// ModelDeploymentID identifies a model deployment.
type ModelDeploymentID = entity.ID[Kind]
