package entity

// RuntimeVariantPresetKind is the entity kind of a runtime variant preset.
type RuntimeVariantPresetKind struct{}

// Type returns "runtime_variant_preset".
func (RuntimeVariantPresetKind) Type() Type { return "runtime_variant_preset" }

// RuntimeVariantPresetID identifies a runtime variant preset.
type RuntimeVariantPresetID = ID[RuntimeVariantPresetKind]
