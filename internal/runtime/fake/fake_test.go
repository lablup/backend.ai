package fake_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

func agent() entity.AgentID { return entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())) }

func TestACreateRequestIsIdempotentAndCounted(t *testing.T) {
	k := fake.NewKernels()
	req := session.KernelRequest{Name: "k1", AgentID: agent()}
	for range 2 {
		if _, err := k.CreateKernel(t.Context(), req); err != nil {
			t.Fatalf("CreateKernel: %v", err)
		}
	}
	if k.State("k1") != session.ObservedRunning || k.Creates("k1") != 2 {
		t.Fatalf("state %s, creates %d, want running and 2 requests", k.State("k1"), k.Creates("k1"))
	}
	got, err := k.Observe(t.Context(), []string{"k1", "other"})
	if err != nil || len(got) != 2 || got[0].State != session.ObservedRunning || got[1].State != session.ObservedAbsent {
		t.Fatalf("Observe = %+v, %v, want running and absent", got, err)
	}
}

func TestAKernelRunsOnTheAgentTheTestChose(t *testing.T) {
	k := fake.NewKernels()
	other := agent()
	k.RunOn("k1", other)
	if _, err := k.CreateKernel(t.Context(), session.KernelRequest{Name: "k1", AgentID: agent()}); err != nil {
		t.Fatal(err)
	}
	got, _ := k.Observe(t.Context(), []string{"k1"})
	if got[0].AgentID == nil || *got[0].AgentID != other {
		t.Fatalf("agent = %v, want %v", got[0].AgentID, other)
	}
}

func TestAKilledKernelReportsItsExitCodeAndADisappearedOneIsAbsent(t *testing.T) {
	k := fake.NewKernels()
	if _, err := k.CreateKernel(t.Context(), session.KernelRequest{Name: "k1", AgentID: agent()}); err != nil {
		t.Fatal(err)
	}
	if err := k.Kill("k1", 3); err != nil {
		t.Fatal(err)
	}
	got, _ := k.Observe(t.Context(), []string{"k1"})
	if got[0].State != session.ObservedTerminated || got[0].ExitCode == nil || *got[0].ExitCode != 3 {
		t.Fatalf("report = %+v, want terminated with exit code 3", got[0])
	}
	k.Disappear("k1")
	if k.State("k1") != session.ObservedAbsent {
		t.Fatalf("state = %s, want absent", k.State("k1"))
	}
}

func TestRejectAndFailNext(t *testing.T) {
	k := fake.NewKernels()
	k.Reject("k1", "bad", "no")
	reply, err := k.CreateKernel(t.Context(), session.KernelRequest{Name: "k1", AgentID: agent()})
	if err != nil || !reply.Rejected || reply.Code != "bad" {
		t.Fatalf("reply = %+v, %v, want a rejection", reply, err)
	}
	k.FailNext(errors.New("down"))
	if err := k.DeleteKernel(t.Context(), "k1"); err == nil {
		t.Fatal("DeleteKernel after FailNext = nil, want the error")
	}
	if err := k.DeleteKernel(t.Context(), "k1"); err != nil {
		t.Fatalf("the failure is for one call: %v", err)
	}
}

func TestANetworkIsCreatedAndDeleted(t *testing.T) {
	n := fake.NewNetworks()
	id := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	name := id.UUID().String()
	if _, err := n.CreateNetwork(t.Context(), network.Request{ID: id, Name: "n1"}); err != nil {
		t.Fatal(err)
	}
	got, _ := n.Observe(t.Context(), []string{name})
	if got[0].State != network.ObservedCreated {
		t.Fatalf("state = %s, want created", got[0].State)
	}
	if err := n.DeleteNetwork(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	got, _ = n.Observe(t.Context(), []string{name})
	if got[0].State != network.ObservedAbsent {
		t.Fatalf("state = %s, want absent", got[0].State)
	}
}
