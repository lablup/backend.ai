package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// imageMachine is the slot of the Machine of `images`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func imageMachine() machineSlot {
	return unbuilt{tbl: "images", typ: entity.ImageKind{}.Type()}
}
