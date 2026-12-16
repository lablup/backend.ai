package sessionsrest

import (
	"context"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// computeOps records the input of ComputeSchedule and answers a fixed list.
type computeOps struct {
	sessionapi.Ops
	got session.ComputeInput
}

func (o *computeOps) ComputeSchedule(_ context.Context, in session.ComputeInput) ([]session.KernelFit, error) {
	o.got = in
	return []session.KernelFit{
		{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "2.000000"}}, Architecture: "x86_64", Success: true},
		{
			Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "6.000000"}}, Architecture: "aarch64",
			RequiredReduction: []session.SlotInput{{SlotName: "cpu", Quantity: "2.000000"}},
		},
		{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "9.000000"}}, Architecture: "x86_64"},
	}, nil
}

// The REST handler and the GraphQL resolver of computeSchedule pass the same input to the store
// and answer the same values: the test of the resolver (TestComputeScheduleAnswersAsTheRESTHandler)
// holds the same input and the same expected values.
func TestComputeScheduleAnswersAsTheGraphQLResolver(t *testing.T) {
	project, group, agent := uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("00000000-0000-7000-8000-000000000002"), uuid.MustParse("00000000-0000-7000-8000-000000000003")
	ops := &computeOps{}
	h := &Handler{ops: ops}
	agents := []uuid.UUID{agent}
	resources := []gen.ResourceSlotQuantityInput{{SlotName: "cpu", Quantity: "2"}}
	out, err := h.ComputeSchedule(t.Context(), gen.ComputeScheduleRequestObject{Body: &gen.ComputeScheduleInput{
		ProjectId: project, ResourceGroupId: group, ClusterMode: gen.MultiNode, DesignatedAgentIds: &agents,
		Kernels: []gen.ComputeScheduleKernelResourceInput{{Resources: &resources}, {}, {}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := session.ComputeInput{
		ProjectID: entity.NewID[entity.ProjectKind](project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](group),
		ClusterMode: session.MultiNode, DesignatedAgents: []entity.AgentID{entity.NewID[entity.AgentKind](agent)},
		Kernels: []session.ComputeKernel{{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "2"}}}, {}, {}},
	}
	if !reflect.DeepEqual(ops.got, want) {
		t.Fatalf("input = %+v, want %+v", ops.got, want)
	}
	payload := out.(gen.ComputeSchedule200JSONResponse)
	type slot struct{ name, quantity string }
	flat := func(in []gen.ResourceSlotQuantity) (out []slot) {
		for _, s := range in {
			out = append(out, slot{s.SlotName, string(s.Quantity)})
		}
		return out
	}
	r := payload.Results
	if len(r) != 3 || !r[0].Success || r[0].ReasonHint != nil || r[0].RequestedArchitecture != "x86_64" {
		t.Fatalf("results = %+v", r)
	}
	if r[1].Success || r[1].ReasonHint == nil || r[1].ReasonHint.RequiredReduction == nil ||
		!reflect.DeepEqual(flat(*r[1].ReasonHint.RequiredReduction), []slot{{"cpu", "2.000000"}}) {
		t.Errorf("the result of a kernel that does not fit = %+v", r[1])
	}
	if r[2].Success || r[2].ReasonHint == nil || r[2].ReasonHint.RequiredReduction != nil {
		t.Errorf("the result with no slot short = %+v, want a hint with no reduction", r[2])
	}
	if !reflect.DeepEqual(flat(r[1].RequestedSlots), []slot{{"cpu", "6.000000"}}) {
		t.Errorf("requested slots = %+v", r[1].RequestedSlots)
	}
}
