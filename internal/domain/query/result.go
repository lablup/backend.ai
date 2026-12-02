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

// Result is one page of a search.
type Result[T any] struct {
	Items       []T
	Total       int
	HasNext     bool
	HasPrevious bool
	StartCursor string
	EndCursor   string
}
