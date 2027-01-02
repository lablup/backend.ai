package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

const (
	rejectCode    = "invalid_claim"
	rejectMessage = "the ResourceClaim is invalid"
)

// rejectsCreate is the fake runtime that prepares the kernel name and rejects its create request,
// so what the preparation made is still there.
type rejectsCreate struct {
	fake.TargetedKernels
	name string
}

func (r rejectsCreate) CreateKernel(ctx context.Context, req session.KernelRequest) (session.Reply, error) {
	if req.Name == r.name {
		return session.Reply{Rejected: true, Code: rejectCode, Message: rejectMessage}, nil
	}
	return r.TargetedKernels.CreateKernel(ctx, req)
}

// assertRejectedEnd waits for the session to end without a forced termination and checks that
// the agent has its quantity back and the history keeps the reason of the rejection.
func (e *env) assertRejectedEnd(id uuid.UUID) {
	e.t.Helper()
	e.waitState(id, "terminated")
	if r, u := e.occupied(agentAID()); r != 0 || u != 0 {
		e.t.Fatalf("agent reserved %d used %d, want 0 and 0", r, u)
	}
	var n int
	err := e.pool.QueryRow(e.t.Context(), `SELECT count(*) FROM transition_history
		WHERE target_type = 'session' AND target_id = $1 AND category = 'state' AND result = 'failure' AND phase = 'fail'
			AND error_code = $2 AND message LIKE '%' || $3 || '%'`, id, rejectCode, rejectMessage).Scan(&n)
	if err != nil {
		e.t.Fatal(err)
	}
	if n == 0 {
		e.t.Fatal("no history row of the session has the reason of the rejection")
	}
}

// A session whose preparation request is rejected, so the runtime holds nothing of its kernel,
// ends.
func TestASessionWhosePreparationIsRejectedEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "prepare rejected")
	rt := fake.NewTargetedKernels()
	rt.Reject(kernel.String(), rejectCode, rejectMessage)
	e.start(rt)
	e.assertRejectedEnd(id)
}

// A session whose create request is rejected, while the runtime holds what the preparation
// made, ends and the runtime is asked to delete it.
func TestASessionWhoseCreationIsRejectedEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "create rejected")
	rt := rejectsCreate{TargetedKernels: fake.NewTargetedKernels(), name: kernel.String()}
	e.start(rt)
	e.assertRejectedEnd(id)
	e.waitUntil("the runtime to be asked to delete the kernel", func() bool { return rt.Terminates(kernel.String()) > 0 })
}

// A session of two kernels of which one is rejected ends with both kernels terminated.
func TestASessionWithOneRejectedKernelEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, first := e.AddSession(e.GroupA, "one of two rejected")
	second := e.AddKernel(id, 2)
	rt := rejectsCreate{TargetedKernels: fake.NewTargetedKernels(), name: second.String()}
	e.start(rt)
	e.assertRejectedEnd(id)
	for _, k := range []uuid.UUID{first, second} {
		if got := e.KernelState(k); got != "terminated" {
			t.Fatalf("kernel %s state = %s, want terminated", k, got)
		}
		e.waitUntil("the runtime to be asked to delete the kernel", func() bool { return rt.Terminates(k.String()) > 0 })
	}
}
