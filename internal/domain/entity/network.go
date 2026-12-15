package entity

// NetworkKind is the entity kind of a network.
type NetworkKind struct{}

// Type returns "network".
func (NetworkKind) Type() Type { return "network" }

// NetworkID identifies a network.
type NetworkID = ID[NetworkKind]
