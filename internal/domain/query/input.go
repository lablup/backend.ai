package query

import "github.com/lablup/backend.ai/internal/domain/entity"

// OffsetInput is the input of an offset search.
type OffsetInput interface {
	OffsetPage() Page
}

// CursorInput is the input of a cursor search.
type CursorInput interface {
	// CursorAfter is the cursor of the last row of the previous page; nil starts from the first.
	CursorAfter() *string
}

// Scope is a scope a scoped operation runs in: an entity id, or a target of the dangling
// field rows.
type Scope interface {
	Runtime() entity.RuntimeID
}
