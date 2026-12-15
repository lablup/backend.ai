package entity

// ModelCardKind is the entity kind of a model card.
type ModelCardKind struct{}

// Type returns "model_card".
func (ModelCardKind) Type() Type { return "model_card" }

// ModelCardID identifies a model card.
type ModelCardID = ID[ModelCardKind]
