package entity

// StoragePolicyKind is the entity kind of a storage policy.
type StoragePolicyKind struct{}

// Type returns "storage_policy".
func (StoragePolicyKind) Type() Type { return "storage_policy" }

// StoragePolicyID identifies a storage policy.
type StoragePolicyID = ID[StoragePolicyKind]
