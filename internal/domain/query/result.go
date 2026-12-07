package query

// Direction is the sort direction of an order.
type Direction int

// The sort directions.
const (
	Asc Direction = iota
	Desc
)

// Order sorts by the field F in the given direction. F is the per-entity order field type.
type Order[F comparable] struct {
	Field     F
	Direction Direction
}

// Failure is an item a partial bulk operation did not process and the reason. I is the
// id type of the entity.
type Failure[I any] struct {
	ID  I
	Err error
}

// Partial is the answer of a partial bulk operation: the items processed, as they stand
// after it, and the ones that were not, each with its reason. A failed item is not an
// error of the operation.
type Partial[I, T any] struct {
	Successes []T
	Failed    []Failure[I]
}

// Result is one page of a search.
type Result[T any] struct {
	Items       []T
	Total       int
	HasNext     bool
	HasPrevious bool
}
