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

// ScopedInput names the scopes an operation runs in.
type ScopedInput interface {
	ScopeIDs() []entity.RuntimeID
}

// ScopedOffsetInput is the input of an offset search within scopes.
type ScopedOffsetInput interface {
	OffsetInput
	ScopedInput
}

// ScopedCursorInput is the input of a cursor search within scopes.
type ScopedCursorInput interface {
	CursorInput
	ScopedInput
}
