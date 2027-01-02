package app_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// The build of the test fails when a runtime of runtime/kubernetes does not fit its Machine.
func TestTheRuntimesFitTheMachines(t *testing.T) {
	t.Parallel()
	var rt kubernetes.Runtime
	var _ environment.KernelRuntime = rt.Kernels()
}

func TestTheNetworkRuntimeFitsTheMachine(t *testing.T) {
	t.Parallel()
	var rt kubernetes.Runtime
	var _ environment.NetworkRuntime = rt.Networks()
}
