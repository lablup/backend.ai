package environment_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// hung is an environment whose reads end only with their context.
type hung struct {
	*environment.FakeEnvironment
	calls *atomic.Int32
}

func (h hung) Kernels() environment.KernelRuntime {
	return hungKernels{Kernels: h.Kernel, calls: h.calls}
}

type hungKernels struct {
	*fake.Kernels
	calls *atomic.Int32
}

func (h hungKernels) ConfirmAbsent(ctx context.Context, _ []string) ([]session.KernelAbsence, error) {
	h.calls.Add(1)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAnEnvironmentThatDoesNotAnswerHoldsUpNoConfirmationOfAnother(t *testing.T) {
	silent := hung{FakeEnvironment: environment.NewFakeEnvironment("hung"), calls: new(atomic.Int32)}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1, ConfirmTimeout: 50 * time.Millisecond}, nil,
		byName{"hung": silent, "other": environment.NewFakeEnvironment("other")})
	if err != nil {
		t.Fatal(err)
	}
	hungID, otherID, group := newID(), newID(), newGroupID()
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(hungID, "hung", group), registration(otherID, "other", group)}); err != nil {
		t.Fatal(err)
	}
	targets := []session.KernelTarget{{Name: "a", EnvironmentID: &hungID}, {Name: "b", EnvironmentID: &hungID}, {Name: "c", EnvironmentID: &otherID}}
	// Without the limit of the router the call ends with this context and the test fails.
	ctx, cancel := context.WithTimeout(t.Context(), watchLimit)
	defer cancel()
	got, err := environment.NewSessionRouter(reg).ConfirmAbsent(ctx, targets)
	if err != nil || !slices.Equal(got, []session.KernelAbsence{{Name: "c", Absent: true}}) {
		t.Fatalf("ConfirmAbsent = %+v, %v, want the kernel of the other environment alone", got, err)
	}
	if ctx.Err() != nil {
		t.Fatal("the call waited for the environment that does not answer")
	}
	if n := silent.calls.Load(); n != 1 {
		t.Fatalf("the silent environment was asked %d times, want once for all its kernels", n)
	}
}
