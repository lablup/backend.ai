package entity

// EntityLabelKind is the field kind of a row of entity_labels. The owner of a row is the
// entity named by its type and id, and the kind of the owner is not fixed.
type EntityLabelKind struct{}

// FieldType returns "entity_label".
func (EntityLabelKind) FieldType() Type { return "entity_label" }

// Dangling implements DanglingFieldKind.
func (EntityLabelKind) Dangling() {}

// EntityLabelID identifies a row of entity_labels.
type EntityLabelID = FieldID[EntityLabelKind]
