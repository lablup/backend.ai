package resolver

import (
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/frametest"
	"github.com/lablup/backend.ai/internal/api/frametest/graphql/gen"
)

// frameTypeName is the GraphQL type name of the test entity.
const frameTypeName = "Frame"

func toNode(f frametest.Frame) *gen.Frame {
	return &gen.Frame{ID: compat.EncodeID(frameTypeName, f.ID), Name: f.Name}
}
