package kubernetes_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func node(name string, pool bool, ready corev1.ConditionStatus, cordoned bool) *corev1.Node {
	meta := metav1.ObjectMeta{Name: name}
	if pool {
		meta.Labels = map[string]string{"backend.ai/node-pool": "kernel"}
	}
	return &corev1.Node{
		ObjectMeta: meta,
		Spec:       corev1.NodeSpec{Unschedulable: cordoned},
		Status: corev1.NodeStatus{
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: ready}},
			Allocatable: allocatable(),
			NodeInfo:    corev1.NodeSystemInfo{Architecture: "amd64", KubeletVersion: "v1.37.0"},
		},
	}
}

func slice(name, driver, node string, devices int) *resourcev1.ResourceSlice {
	s := &resourcev1.ResourceSlice{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: resourcev1.ResourceSliceSpec{Driver: driver, NodeName: &node}}
	for range devices {
		s.Spec.Devices = append(s.Spec.Devices, resourcev1.Device{Name: "d"})
	}
	return s
}

func TestNodesReportsReadySchedulableNodesOfThePool(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) {
		o.EnvironmentName = "prod"
		o.Now = testNow
	},
		node("a", true, corev1.ConditionTrue, false),
		node("gpu", true, corev1.ConditionTrue, false),
		node("cordoned", true, corev1.ConditionTrue, true),
		node("down", true, corev1.ConditionFalse, false),
		node("other-pool", false, corev1.ConditionTrue, false),
		slice("s1", "gpu.nvidia.com", "gpu", 2),
		slice("s2", "gpu.nvidia.com", "gpu", 2),
		slice("s3", "other.example", "a", 4),
	)
	e.start(t)
	got, err := e.rt.Nodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "prod_a" || got[1].Name != "prod_gpu" {
		t.Fatalf("reports = %+v, want prod_a and prod_gpu", got)
	}
	caps := func(r agent.Report) map[string]string {
		m := map[string]string{}
		for _, c := range r.Capacities {
			m[c.SlotName] = c.Capacity
		}
		return m
	}
	if c := caps(got[0]); c["cpu"] != "3.92" || c["mem"] != "8589934592" || c["cuda.device"] != "0" {
		t.Errorf("capacities of a = %v, want cpu 3.92, mem in bytes, cuda.device 0", c)
	}
	if c := caps(got[1]); c["cuda.device"] != "4" {
		t.Errorf("capacities of gpu = %v, want 4 cuda devices", c)
	}
	for _, r := range got {
		if err := r.Validate(); err != nil {
			t.Errorf("report %s is invalid: %v", r.Name, err)
		}
		if r.Status != agent.StatusAlive || r.Architecture != "x86_64" || r.Version != "v1.37.0" {
			t.Errorf("report = %+v", r)
		}
	}
}

func TestTheLimiterWaitsForASlot(t *testing.T) {
	hold, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	e := newRemoteEnv(t, func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() {
			close(hold)
			<-release
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"kind":"Secret","apiVersion":"v1","metadata":{"name":"x"}}`))
	}, func(o *kubernetes.Options) { o.ConcurrencyLimit = 1 })
	done := make(chan error, 1)
	go func() {
		_, err := e.rt.Kernels().PrepareKernel(t.Context(), newKernel(e.dir.add("a")))
		done <- err
	}()
	<-hold
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	reply, err := e.rt.Kernels().PrepareKernel(ctx, newKernel(e.dir.add("b")))
	if err == nil || reply.Rejected || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a request while the slot is held = %+v, %v, want a retryable deadline error", reply, err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("the first request = %v", err)
	}
}

func allocatable() corev1.ResourceList {
	l := make(corev1.ResourceList)
	l[corev1.ResourceCPU] = resource.MustParse("3920m")
	l[corev1.ResourceMemory] = resource.MustParse("8Gi")
	return l
}
