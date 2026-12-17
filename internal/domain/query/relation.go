package query

// Relation is a filter on a relation of an entity, with the modes of BEP-1060: some, every and
// none match the related rows with a condition F, exists tells whether there is a related row
// at all. The modes that are set apply together; a filter that sets no mode, and a mode with an
// empty condition, are invalid.
//
// Some and none read a to-one relation as well: the target row is the only related row.
type Relation[F any] struct {
	Some   *F
	Every  *F
	None   *F
	Exists *bool
}
