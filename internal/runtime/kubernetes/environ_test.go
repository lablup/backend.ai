package kubernetes_test

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// The rule the domain packages refuse names with is the one the runtime refuses them with, and
// is the one of Kubernetes: a name of an environment variable a Secret may hold.
func TestTheEnvironNameRuleOfTheDomainIsTheOneOfTheRuntime(t *testing.T) {
	const longest = 253
	names := []string{
		"A", "_", "-a", "a.b", "a-b", ".a", ".", "..", "..a", "a..b", "1A", "A1", "", "A=B", "A B", "A/B", "é", "A\n",
		"bootstrap.sh", strings.Repeat("a", longest), strings.Repeat("a", longest+1),
	}
	e := newEnv(t, nil)
	for _, name := range names {
		takes := len(name) <= longest && len(validation.IsEnvVarName(name)) == 0 && name != "bootstrap.sh"
		if why := resourceopts.EnvironNameRefusal(name); (why == "") != takes {
			t.Errorf("EnvironNameRefusal(%q) = %q, want taken %v", name, why, takes)
		}
		req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.Environ = map[string]string{name: "x"} })
		reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
		if err != nil || reply.Rejected == takes {
			t.Errorf("PrepareKernel of %q = %+v, %v, want taken %v", name, reply, err, takes)
		}
	}
}
