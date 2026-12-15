package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// credentialMachine is the slot of the Machine of `credentials`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func credentialMachine() machineSlot {
	return unbuilt{tbl: "credentials", typ: entity.CredentialKind{}.Type()}
}
