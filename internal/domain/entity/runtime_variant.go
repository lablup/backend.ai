package entity

// RuntimeVariantKind is the entity kind of a runtime variant.
type RuntimeVariantKind struct{}

// Type returns "runtime_variant".
func (RuntimeVariantKind) Type() Type { return "runtime_variant" }

// RuntimeVariantID identifies a runtime variant.
type RuntimeVariantID = ID[RuntimeVariantKind]
