package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// projectMachine is the slot of the Machine of `projects`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func projectMachine() machineSlot {
	return unbuilt{tbl: "projects", typ: entity.ProjectKind{}.Type()}
}
