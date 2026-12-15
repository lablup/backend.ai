package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// deploymentMachine is the slot of the Machine of `deployments`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func deploymentMachine() machineSlot {
	return unbuilt{tbl: "deployments", typ: entity.DeploymentKind{}.Type()}
}
