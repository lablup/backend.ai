package graph

import (
	"context"
	"sync/atomic"
)

type changeKey struct{}

// ChangeMark tells whether the functions called with its context changed who holds a
// permission: a membership, a share, an ownership or a governance.
type ChangeMark struct {
	changed atomic.Bool
}

// WithChangeMark returns a context whose Writer calls set the mark.
func WithChangeMark(ctx context.Context) (context.Context, *ChangeMark) {
	m := &ChangeMark{}
	return context.WithValue(ctx, changeKey{}, m), m
}

// Changed reports whether a call with the context of the mark changed a permission.
func (m *ChangeMark) Changed() bool { return m.changed.Load() }

// markChanged sets the mark of ctx, if it has one. A provision and the created_in scopes
// of a new entity do not call it.
func markChanged(ctx context.Context) {
	if m, ok := ctx.Value(changeKey{}).(*ChangeMark); ok {
		m.changed.Store(true)
	}
}
