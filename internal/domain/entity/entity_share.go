package entity

// EntityShareKind is the entity kind of an entity share.
type EntityShareKind struct{}

// Type returns "entity_share".
func (EntityShareKind) Type() Type { return "entity_share" }

// EntityShareID identifies an entity share.
type EntityShareID = ID[EntityShareKind]
