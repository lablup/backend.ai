package resolver

import "github.com/lablup/backend.ai/internal/api/frametest"

// Resolver is the root resolver of the test schema: one Service field for the
// test entity.
type Resolver struct {
	FrameService frametest.Service
}
