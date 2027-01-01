package app

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
)

// A resolver is not given the deployment Ops of a slot whose store is not built.
func TestDeploymentSlotConnectNeedsTheStore(t *testing.T) {
	t.Parallel()
	if err := (&deploymentSlot{}).connect(&resolver.Resolver{}); err == nil {
		t.Fatal("connect of an unbuilt slot is an error")
	}
}
