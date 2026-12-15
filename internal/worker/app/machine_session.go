package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// sessionMachine is the slot of the Machine of `sessions`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func sessionMachine() machineSlot {
	return unbuilt{tbl: "sessions", typ: entity.SessionKind{}.Type()}
}
