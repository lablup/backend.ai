package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// vFolderMachine is the slot of the Machine of `vfolders`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func vFolderMachine() machineSlot {
	return unbuilt{tbl: "vfolders", typ: entity.VFolderKind{}.Type()}
}
