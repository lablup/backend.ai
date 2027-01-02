package kubernetes_test

import (
	"maps"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func TestThePodCarriesTheMetricsEndpointOutsideTheHash(t *testing.T) {
	e := newEnv(t, nil)
	plain := newKernel(e.dir.add("node-a"))
	withMetrics := newKernel(plain.AgentID, func(r *session.KernelRequest) {
		r.Kernel, r.Name, r.SessionID = plain.Kernel, plain.Name, plain.SessionID
		r.Metrics = &metricsendpoint.Endpoint{Port: 8000, Path: "/engine/metrics"}
	})
	prepareAndCreate(t, e, withMetrics)
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), plain.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if port, path := pod.Annotations[kubernetes.AnnotationMetricsPort], pod.Annotations[kubernetes.AnnotationMetricsPath]; port != "8000" || path != "/engine/metrics" {
		t.Errorf("annotations = %v", pod.Annotations)
	}
	// The request without the endpoint has the same spec: the Pod stays.
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), plain); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel without the endpoint = %+v, %v, want accepted", reply, err)
	}

	other := newEnv(t, nil)
	plain.AgentID = other.dir.add("node-a")
	prepareAndCreate(t, other, plain)
	before, err := other.client.CoreV1().Pods(testNamespace).Get(t.Context(), plain.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := before.Annotations[kubernetes.AnnotationHash], pod.Annotations[kubernetes.AnnotationHash]; a == "" || a != b {
		t.Errorf("hash without the endpoint %q, with it %q, want the same", a, b)
	}
	for _, key := range []string{kubernetes.AnnotationMetricsPort, kubernetes.AnnotationMetricsPath} {
		if v, ok := before.Annotations[key]; ok {
			t.Errorf("annotation %s = %q on a kernel with no endpoint", key, v)
		}
	}
	// A Pod made without the annotations is no conflict either.
	withMetrics.AgentID = plain.AgentID
	if reply, err := other.rt.Kernels().CreateKernel(t.Context(), withMetrics); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel of a Pod made without the endpoint = %+v, %v, want accepted", reply, err)
	}
}

func TestTheCollectorPolicyLetsTheCollectorConnect(t *testing.T) {
	for name, want := range map[string]struct {
		mod       func(*kubernetes.Options)
		namespace string
		labels    map[string]string
	}{
		"default": {nil, "bai-logs", map[string]string{"app": "otel-collector"}},
		"options": {func(o *kubernetes.Options) {
			o.CollectorNamespace, o.CollectorPodLabels = "observability", map[string]string{"role": "collector"}
		}, "observability", map[string]string{"role": "collector"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, want.mod)
			prepareAndCreate(t, e, newKernel(e.dir.add("node-a")))
			p, ok := policies(t, e)["bai-collector"]
			if !ok {
				t.Fatal("no policy of the Collector")
			}
			sel := p.Spec.PodSelector
			if sel.MatchLabels[kubernetes.LabelManaged] != "true" || len(sel.MatchExpressions) != 1 ||
				sel.MatchExpressions[0].Key != kubernetes.LabelKind || len(sel.MatchExpressions[0].Values) != 2 {
				t.Errorf("selector = %+v, want the kernel and replica Pods", sel)
			}
			if len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 1 {
				t.Fatalf("ingress = %+v, want one peer", p.Spec.Ingress)
			}
			from := p.Spec.Ingress[0].From[0]
			if from.NamespaceSelector == nil || from.PodSelector == nil || from.IPBlock != nil {
				t.Fatalf("peer = %+v, want the Pods of the labels of a namespace", from)
			}
			if ns := from.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"]; ns != want.namespace {
				t.Errorf("namespace = %q, want %q", ns, want.namespace)
			}
			if !maps.Equal(from.PodSelector.MatchLabels, want.labels) {
				t.Errorf("Pod labels = %v, want %v", from.PodSelector.MatchLabels, want.labels)
			}
		})
	}
}
