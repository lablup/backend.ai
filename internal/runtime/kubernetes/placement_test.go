package kubernetes_test

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const poolKey = "backend.ai/node-pool"

func withNodeValues(values ...string) kernelOpt {
	return func(r *session.KernelRequest) { r.NodeLabelValues = values }
}

func batch(r *session.KernelRequest) { cmd := "python main.py"; r.StartupCommand = &cmd }

// placedSpec returns the Pod spec of the kernel: the one of its Pod, or of the template of its Job.
func placedSpec(t *testing.T, e *env, req session.KernelRequest) corev1.PodSpec {
	t.Helper()
	if req.StartupCommand != nil {
		job, err := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
		if err != nil {
			t.Fatalf("the job is not created: %v", err)
		}
		return job.Spec.Template.Spec
	}
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the pod is not created: %v", err)
	}
	return pod.Spec
}

// wantPlacement checks the required node condition and the tolerations of the values.
func wantPlacement(t *testing.T, spec corev1.PodSpec, values ...string) {
	t.Helper()
	if v, ok := spec.NodeSelector[poolKey]; ok {
		t.Errorf("node selector has %s=%s besides the node condition", poolKey, v)
	}
	if spec.NodeSelector["kubernetes.io/arch"] != "amd64" {
		t.Errorf("node selector = %v, want the architecture", spec.NodeSelector)
	}
	a := spec.Affinity
	if a == nil || a.NodeAffinity == nil || a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		t.Fatalf("affinity = %+v, want a required node condition", a)
	}
	terms := a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	if len(terms) != 1 || len(terms[0].MatchExpressions) != 1 {
		t.Fatalf("node selector terms = %+v, want one condition", terms)
	}
	if m := terms[0].MatchExpressions[0]; m.Key != poolKey || m.Operator != corev1.NodeSelectorOpIn || !slices.Equal(m.Values, values) {
		t.Errorf("node condition = %+v, want %s In %v", m, poolKey, values)
	}
	if len(a.NodeAffinity.PreferredDuringSchedulingIgnoredDuringExecution) != 1 {
		t.Errorf("affinity = %+v, want the preferred node of the agent too", a.NodeAffinity)
	}
	var tolerated []string
	for _, tol := range spec.Tolerations {
		if tol.Key != poolKey || tol.Operator != corev1.TolerationOpEqual || tol.Effect != corev1.TaintEffectNoSchedule {
			t.Errorf("toleration = %+v", tol)
		}
		tolerated = append(tolerated, tol.Value)
	}
	if !slices.Equal(tolerated, values) {
		t.Errorf("tolerated values = %v, want %v", tolerated, values)
	}
}

func TestThePodSelectsTheNodeLabelValuesOfTheRequest(t *testing.T) {
	for name, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), kind, withNodeValues("b", "a"))
			prepareAndCreate(t, e, req)
			wantPlacement(t, placedSpec(t, e, req), "b", "a")
		})
	}
}

// The values are not in the spec hash: a repeated CreateKernel after they changed, or for an
// object made without them (as by the previous version), keeps the object; another difference of
// the spec is still a conflict.
func TestAChangeOfTheNodeLabelValuesIsNotAConflict(t *testing.T) {
	for name, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
		for from, values := range map[string][]string{"other values": {"a"}, "no values": nil} {
			t.Run(name+" made with "+from, func(t *testing.T) {
				e := newEnv(t, nil)
				old := newKernel(e.dir.add("node-a"), kind, withNodeValues(values...))
				prepareAndCreate(t, e, old)
				before := placedSpec(t, e, old)
				again := old
				again.NodeLabelValues = []string{"b", "c"}
				if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
					t.Fatalf("CreateKernel after the values changed = %+v, %v, want accepted", reply, err)
				}
				after := placedSpec(t, e, old)
				if !slices.EqualFunc(before.Tolerations, after.Tolerations, func(a, b corev1.Toleration) bool { return a.Value == b.Value }) {
					t.Errorf("tolerations changed from %v to %v", before.Tolerations, after.Tolerations)
				}
				again.Image += "-other"
				if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
					t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
				}
			})
		}
	}
}

func TestAGivenTolerationIsKeptWithTheValues(t *testing.T) {
	own := corev1.Toleration{Key: "dedicated", Operator: corev1.TolerationOpExists}
	e := newEnv(t, func(o *kubernetes.Options) { o.NodePoolToleration = &own })
	req := newKernel(e.dir.add("node-a"), withNodeValues("a"))
	prepareAndCreate(t, e, req)
	got := placedSpec(t, e, req).Tolerations
	if len(got) != 2 || got[0].Value != "a" || got[1].Key != own.Key {
		t.Errorf("tolerations = %+v, want the one of the value and the given one", got)
	}
}

func TestThePodSelectsTheValuesByTheNodeLabelKey(t *testing.T) {
	const key = "example.com/group"
	e := newEnv(t, func(o *kubernetes.Options) { o.NodeLabelKey = key })
	req := newKernel(e.dir.add("node-a"), withNodeValues("a"))
	prepareAndCreate(t, e, req)
	spec := placedSpec(t, e, req)
	if v, ok := spec.NodeSelector[poolKey]; ok {
		t.Errorf("node selector has %s=%s besides the node condition", poolKey, v)
	}
	terms := spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	if m := terms[0].MatchExpressions[0]; m.Key != key {
		t.Errorf("node condition key = %s, want %s", m.Key, key)
	}
	if len(spec.Tolerations) != 1 || spec.Tolerations[0].Key != key || spec.Tolerations[0].Value != "a" {
		t.Errorf("tolerations = %+v, want one of %s=a", spec.Tolerations, key)
	}
}
