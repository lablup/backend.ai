// Package deploymentgroup holds the kind and the ID type of a deployment group.
package deploymentgroup

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a deployment group: the components of one service and the order
// between them (BEP-1104).
type Kind struct{}

// Type returns "deployment_group".
func (Kind) Type() entity.Type { return "deployment_group" }

// DeploymentGroupID identifies a deployment group.
type DeploymentGroupID = entity.ID[Kind]
