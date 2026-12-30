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
	return func(r *session.KernelRequest) {
		if len(values) > 0 {
			r.NodeLabelKey, r.NodeLabelValues = poolKey, values
		}
	}
}

func batch(r *session.KernelRequest) {
	cmd := "python main.py"
	r.SessionType, r.StartupCommand = session.KindBatch, &cmd
}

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
				again.NodeLabelKey, again.NodeLabelValues = poolKey, []string{"b", "c"}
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

// The key of the request places the Pod, also when the runtime was built with an earlier one.
func TestThePodSelectsTheValuesByTheNodeLabelKeyOfTheRequest(t *testing.T) {
	const key = "example.com/group"
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), withNodeValues("a"))
	req.NodeLabelKey = key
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

// withPool is the runtime of the same cluster after its registration changed the label.
func withPool(t *testing.T, e *env, key, value string) *env {
	t.Helper()
	rt, err := kubernetes.New(t.Context(), kubernetes.Options{
		Client: e.client, MetadataClient: kubernetes.MetadataOf(e.client), Namespace: testNamespace,
		Directory: e.dir, Registries: registries{}, NodePoolLabel: key, NodePoolValue: value,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &env{rt: rt, client: e.client, dir: e.dir}
}

// placedByValues rewrites the placement of the Pod of the kernel as the earlier version that placed
// by the values left it, with the hash that has the node pool.
func placedByValues(t *testing.T, e *env, req session.KernelRequest) {
	t.Helper()
	pods := e.client.CoreV1().Pods(testNamespace)
	pod, err := pods.Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	delete(pod.Spec.NodeSelector, poolKey)
	pod.Spec.Affinity = &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{
			MatchExpressions: []corev1.NodeSelectorRequirement{{Key: poolKey, Operator: corev1.NodeSelectorOpIn, Values: []string{"a"}}},
		}}},
	}}
	if _, err := pods.Update(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

// A repeated CreateKernel after the label of the cluster changed keeps the object, one of an earlier
// version too; another difference of the spec is still a conflict.
func TestAChangeOfTheClusterLabelIsNotAConflict(t *testing.T) {
	type change struct {
		earlier, byValues bool
		key, value        string
	}
	for name, c := range map[string]change{
		"key and value":                          {key: "example.com/group", value: "other"},
		"earlier object by pool, key and value":  {earlier: true, key: "example.com/group", value: "other"},
		"earlier object by values, nothing":      {earlier: true, byValues: true, key: poolKey, value: "kernel"},
		"earlier object by values, only the key": {earlier: true, byValues: true, key: "example.com/group", value: "kernel"},
	} {
		for kindName, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
			if c.byValues && kindName == "job" {
				continue
			}
			t.Run(name+" "+kindName, func(t *testing.T) {
				e := newEnv(t, nil)
				old := newKernel(e.dir.add("node-a"), kind, withNodeValues("a"))
				if c.earlier {
					// Without a key the node pool is in the hash, as earlier versions made it.
					old.NodeLabelKey, old.NodeLabelValues = "", nil
				}
				prepareAndCreate(t, e, old)
				if c.byValues {
					placedByValues(t, e, old)
				}
				after := withPool(t, e, c.key, c.value)
				again := old
				again.NodeLabelKey, again.NodeLabelValues = c.key, []string{"a"}
				if reply, err := after.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
					t.Fatalf("CreateKernel after the label changed = %+v, %v, want accepted", reply, err)
				}
				again.Image += "-other"
				if reply, err := after.rt.Kernels().CreateKernel(t.Context(), again); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
					t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
				}
			})
		}
	}
}

// A kernel whose resource group selects no value of the cluster gets no Pod on the node pool; the
// request is retried, and succeeds on a Pod made before.
func TestAKernelWithoutANodeLabelValueIsNotPlaced(t *testing.T) {
	for name, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), kind, withNodeValues("a"))
			left := req
			left.NodeLabelValues = nil
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), left); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
			}
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), left); err == nil || reply.Rejected {
				t.Fatalf("CreateKernel without a value = %+v, %v, want an error to retry", reply, err)
			}
			pods, err := e.client.CoreV1().Pods(testNamespace).List(t.Context(), metav1.ListOptions{})
			if err != nil || len(pods.Items) != 0 {
				t.Fatalf("pods = %d, %v, want none", len(pods.Items), err)
			}
			jobs, err := e.client.BatchV1().Jobs(testNamespace).List(t.Context(), metav1.ListOptions{})
			if err != nil || len(jobs.Items) != 0 {
				t.Fatalf("jobs = %d, %v, want none", len(jobs.Items), err)
			}
			secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "env-"+req.Name, metav1.GetOptions{})
			if err != nil || secret.Annotations[kubernetes.AnnotationCreated] != "" {
				t.Fatalf("environ secret = %+v, %v, want not marked created", secret, err)
			}
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("CreateKernel with a value = %+v, %v, want accepted", reply, err)
			}
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), left); err != nil || reply.Rejected {
				t.Errorf("CreateKernel without a value of an existing object = %+v, %v, want accepted", reply, err)
			}
		})
	}
}

// The excluded nodes are one field condition each in the required term, and are not in the hash: a
// repeated CreateKernel after they changed keeps the object.
func TestThePodExcludesTheNodesOfTheRequest(t *testing.T) {
	for name, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), kind, withNodeValues("a"))
			req.ExcludedNodes = []string{"node-b", "node-c"}
			prepareAndCreate(t, e, req)
			spec := placedSpec(t, e, req)
			wantPlacement(t, spec, "a")
			var excluded []string
			for _, m := range spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0].MatchFields {
				if m.Key != "metadata.name" || m.Operator != corev1.NodeSelectorOpNotIn || len(m.Values) != 1 {
					t.Fatalf("field condition = %+v, want metadata.name NotIn one node", m)
				}
				excluded = append(excluded, m.Values[0])
			}
			if !slices.Equal(excluded, req.ExcludedNodes) {
				t.Errorf("excluded nodes = %v, want %v", excluded, req.ExcludedNodes)
			}
			again := req
			again.ExcludedNodes = []string{"node-d"}
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
				t.Errorf("CreateKernel after the excluded nodes changed = %+v, %v, want accepted", reply, err)
			}
		})
	}
}
