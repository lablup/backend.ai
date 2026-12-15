package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// userMachine is the slot of the Machine of `users`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func userMachine() machineSlot {
	return unbuilt{tbl: "users", typ: entity.UserKind{}.Type()}
}
