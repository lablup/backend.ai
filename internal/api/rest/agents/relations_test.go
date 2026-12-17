package agentsrest

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
)

func TestKernelRelationRejectsAnUnknownStateWithTheAgentCode(t *testing.T) {
	bad := gen.KernelState("NOT_A_STATE")
	r := gen.KernelRelationFilter{Some: &gen.KernelFilter{State: &gen.KernelStateEnumFilter{Equals: &bad}}}
	if _, err := kernelRelation(&r); !errors.Is(err, agentapi.InvalidFilter("")) {
		t.Fatalf("kernelRelation = %v, want the agent filter error", err)
	}
}

func TestKernelRelationKeepsNilAsNil(t *testing.T) {
	got, err := kernelRelation(nil)
	if err != nil || got != nil {
		t.Fatalf("kernelRelation(nil) = %v, %v; want nil", got, err)
	}
}
