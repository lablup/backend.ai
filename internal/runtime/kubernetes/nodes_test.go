package kubernetes_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"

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

// slice is a ResourceSlice with the given devices, each with a memory capacity of the given bytes.
func slice(name, driver, node string, memory ...string) *resourcev1.ResourceSlice {
	s := &resourcev1.ResourceSlice{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: resourcev1.ResourceSliceSpec{Driver: driver, NodeName: &node}}
	for _, m := range memory {
		d := resourcev1.Device{Name: "d"}
		if m != "" {
			d.Capacity = map[resourcev1.QualifiedName]resourcev1.DeviceCapacity{"memory": {Value: resource.MustParse(m)}}
		}
		s.Spec.Devices = append(s.Spec.Devices, d)
	}
	return s
}

func TestNodesReportsEveryValueOfTheNodeLabelKey(t *testing.T) {
	labeled := func(name string, labels map[string]string) *corev1.Node {
		n := node(name, false, corev1.ConditionTrue, false)
		n.Labels = labels
		return n
	}
	e := newEnv(t, func(o *kubernetes.Options) { o.NodeLabelKey = "example.com/group" },
		labeled("a", map[string]string{"example.com/group": "first"}),
		labeled("b", map[string]string{"example.com/group": "second"}),
		labeled("c", map[string]string{"example.com/group": ""}),
		node("d", true, corev1.ConditionTrue, false),
	)
	e.start(t)
	got, err := e.rt.Nodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, r := range got {
		if r.NodeLabelValue == nil {
			t.Fatalf("report %s has no node label value", r.Name)
		}
		values = append(values, r.Name+"="+*r.NodeLabelValue)
	}
	if want := []string{"kubernetes_a=first", "kubernetes_b=second", "kubernetes_c="}; !slices.Equal(values, want) {
		t.Errorf("reports = %v, want %v", values, want)
	}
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
		slice("s1", "gpu.nvidia.com", "gpu", "40Gi", "40Gi"),
		slice("s2", "gpu.nvidia.com", "gpu", "80Gi", ""),
		slice("s3", "other.example", "a", "40Gi", "40Gi"),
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
	if c := caps(got[0]); c["cpu"] != "3.92" || c["mem"] != "8589934592" || len(c) != 2 {
		t.Errorf("capacities of a = %v, want cpu 3.92 and mem in bytes and no GPU slot", c)
	}
	if c := caps(got[1]); c["cuda.mem"] != "85899345920" {
		t.Errorf("capacities of gpu = %v, want cuda.mem as the 2 devices of the smallest memory, 40Gi", c)
	}
	var gpu *agent.Devices
	for _, c := range got[1].Capacities {
		if c.SlotName == "cuda.mem" {
			gpu = c.Devices
		}
	}
	if gpu == nil || gpu.Count != 2 || gpu.Memory != "42949672960" {
		t.Errorf("devices of gpu = %+v, want the 2 devices of 40Gi, the smallest; the 80Gi one is not counted", gpu)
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

// shareable marks the devices of the slice as ones that several claims can share, and gives each
// the attributes.
func shareable(s *resourcev1.ResourceSlice, shared []bool, attrs ...string) *resourcev1.ResourceSlice {
	for i := range s.Spec.Devices {
		d := &s.Spec.Devices[i]
		d.AllowMultipleAllocations = &shared[i]
		if i < len(attrs) && attrs[i] != "" {
			d.Attributes = map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{"type": {StringValue: &attrs[i]}}
		}
	}
	return s
}

func gpuDevices(t *testing.T, e *env, name string) *agent.Devices {
	t.Helper()
	got, err := e.rt.Nodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		if r.Name == "kubernetes_"+name {
			for _, c := range r.Capacities {
				if c.SlotName == "cuda.mem" {
					return c.Devices
				}
			}
		}
	}
	return nil
}

func TestNodesReportsTheShareableDevices(t *testing.T) {
	e := newEnv(t, nil, node("gpu", true, corev1.ConditionTrue, false),
		shareable(slice("s1", "gpu.nvidia.com", "gpu", "80Gi", "80Gi", "80Gi"), []bool{true, false, true}))
	e.start(t)
	if d := gpuDevices(t, e, "gpu"); d == nil || d.Count != 3 || d.Shareable != 2 {
		t.Errorf("devices = %+v, want 3 devices of which 2 are shareable", d)
	}
	e = newEnv(t, nil, node("gpu", true, corev1.ConditionTrue, false), slice("s1", "gpu.nvidia.com", "gpu", "80Gi"))
	e.start(t)
	if d := gpuDevices(t, e, "gpu"); d == nil || d.Count != 1 || d.Shareable != 0 {
		t.Errorf("devices = %+v, want 1 device that is not shareable", d)
	}
}

func TestNodesCountsOnlyTheDevicesWithTheAttributesOfTheDeviceClass(t *testing.T) {
	objs := []k8sruntime.Object{node("gpu", true, corev1.ConditionTrue, false),
		shareable(slice("s1", "gpu.nvidia.com", "gpu", "80Gi", "10Gi", "80Gi"), []bool{false, true, false}, "gpu", "mig", "gpu")}
	e := newEnv(t, func(o *kubernetes.Options) { o.GPUDeviceAttributes = map[string]string{"type": "gpu"} }, objs...)
	e.start(t)
	if d := gpuDevices(t, e, "gpu"); d == nil || d.Count != 2 || d.Memory != "85899345920" || d.Shareable != 0 {
		t.Errorf("devices = %+v, want the 2 devices of type gpu, no MIG device", d)
	}
	e = newEnv(t, nil, objs...)
	e.start(t)
	if d := gpuDevices(t, e, "gpu"); d == nil || d.Count != 1 || d.Memory != "10737418240" {
		t.Errorf("devices = %+v, want the device of the smallest memory without the filter", d)
	}
}

// poolSlice is a slice of a pool of the node with the devices, each of 40Gi.
func poolSlice(name string, pool resourcev1.ResourcePool, devices ...resourcev1.Device) *resourcev1.ResourceSlice {
	node := "gpu"
	for i := range devices {
		devices[i].Capacity = map[resourcev1.QualifiedName]resourcev1.DeviceCapacity{"memory": {Value: resource.MustParse("40Gi")}}
	}
	return &resourcev1.ResourceSlice{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: resourcev1.ResourceSliceSpec{
		Driver: "gpu.nvidia.com", NodeName: &node, Devices: devices,
		Pool: pool,
	}}
}

func poolOf(name string, generation, slices int64) resourcev1.ResourcePool {
	return resourcev1.ResourcePool{Name: name, Generation: generation, ResourceSliceCount: slices}
}

func TestNodesListsTheDevicesOfTheCompletePools(t *testing.T) {
	str := func(v string) resourcev1.DeviceAttribute { return resourcev1.DeviceAttribute{StringValue: &v} }
	named := resourcev1.Device{Name: "d0", Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{
		"example.com/model": str("H100"), "architecture": str("Hopper"), "uuid": str("GPU-a"),
	}}
	e := newEnv(t, func(o *kubernetes.Options) { o.GPUModelAttribute = "example.com/model" },
		node("gpu", true, corev1.ConditionTrue, false),
		poolSlice("old", poolOf("whole", 1, 1), resourcev1.Device{Name: "stale"}),
		poolSlice("new", poolOf("whole", 2, 1), named, resourcev1.Device{Name: "d1"}),
		poolSlice("half-old", poolOf("half", 1, 1), resourcev1.Device{Name: "stale"}),
		poolSlice("half-new", poolOf("half", 2, 2), resourcev1.Device{Name: "d2"}),
	)
	e.start(t)
	got, err := e.rt.Nodes(t.Context())
	if err != nil || len(got) != 1 || got[0].DeviceList == nil {
		t.Fatalf("Nodes = %+v, %v", got, err)
	}
	list := got[0].DeviceList
	if want := []agent.DevicePool{{Driver: "gpu.nvidia.com", Name: "half"}}; !slices.Equal(list.UnknownPools, want) {
		t.Errorf("unknown pools = %v, want %v", list.UnknownPools, want)
	}
	if len(list.Devices) != 2 {
		t.Fatalf("devices = %+v, want d0 and d1 of the newest generation", list.Devices)
	}
	d0, d1 := list.Devices[0], list.Devices[1]
	if d0.Name != "d0" || d0.Pool != "whole" || d0.UUID != "GPU-a" || d0.Model != "H100" || d0.Generation != "Hopper" ||
		d0.Memory != "42949672960" || !strings.Contains(string(d0.Attributes), `"uuid":{"string":"GPU-a"}`) {
		t.Errorf("d0 = %+v", d0)
	}
	if d1.Name != "d1" || d1.UUID != "" || d1.Model != "" || d1.Generation != "" || string(d1.Attributes) != "{}" {
		t.Errorf("d1 = %+v, want no UUID, model or generation", d1)
	}
}
