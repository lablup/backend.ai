package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// networkMachine is the slot of the Machine of `networks`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func networkMachine() machineSlot {
	return unbuilt{tbl: "networks", typ: entity.NetworkKind{}.Type()}
}
