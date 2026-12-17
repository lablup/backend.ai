package kubernetes_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func TestBackendArchMapsTheKubernetesNames(t *testing.T) {
	tests := map[string]string{
		"arm64":   "aarch64",
		"amd64":   "x86_64",
		"386":     "x86",
		"riscv64": "riscv64",
	}
	for kube, want := range tests {
		t.Run(kube, func(t *testing.T) {
			if got := kubernetes.BackendArch(kube); got != want {
				t.Errorf("BackendArch(%q) = %q, want %q", kube, got, want)
			}
			if got := kubernetes.KubeArch(want); got != kube {
				t.Errorf("KubeArch(%q) = %q, want the round trip back to %q", want, got, kube)
			}
		})
	}
}
