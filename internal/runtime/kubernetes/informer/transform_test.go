package informer

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTheCacheKeepsNoManagedFields(t *testing.T) {
	meta := &metav1.PartialObjectMetadata{
		ObjectMeta: metav1.ObjectMeta{Name: "s", Annotations: map[string]string{"a": "b"}, ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
	}
	got, err := Transform(meta)
	if err != nil {
		t.Fatal(err)
	}
	slim := got.(*metav1.PartialObjectMetadata)
	if len(slim.ManagedFields) != 0 || slim.Name != "s" || slim.Annotations["a"] != "b" {
		t.Errorf("metadata = %+v, want the name and the annotations without the managed fields", slim)
	}
	pod, _ := Transform(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
		Spec:       corev1.PodSpec{NodeName: "n", Containers: []corev1.Container{{Name: "c"}}},
	})
	if p := pod.(*corev1.Pod); p.Spec.NodeName != "n" || len(p.Spec.Containers) != 0 || len(p.ManagedFields) != 0 {
		t.Errorf("pod = %+v, want the node and no containers", p.Spec)
	}
}

func TestAResourceSliceKeepsItsPoolAndTheNamesCapacitiesAttributesAndSharingOfItsDevices(t *testing.T) {
	node, shared := "n", true
	got, err := Transform(&resourcev1.ResourceSlice{Spec: resourcev1.ResourceSliceSpec{
		Driver: "gpu.nvidia.com", NodeName: &node, Pool: resourcev1.ResourcePool{Name: "pool", Generation: 3, ResourceSliceCount: 2},
		Devices: []resourcev1.Device{{
			Name: "d0", Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{"a": {}},
			Capacity:                 map[resourcev1.QualifiedName]resourcev1.DeviceCapacity{"memory": {Value: resource.MustParse("1Gi")}},
			AllowMultipleAllocations: &shared,
			Taints:                   []resourcev1.DeviceTaint{{Key: "k"}},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s := got.(*resourcev1.ResourceSlice)
	if s.Spec.Pool.Name != "pool" || s.Spec.Pool.Generation != 3 || len(s.Spec.Devices) != 1 || len(s.Spec.Devices[0].Attributes) != 1 || len(s.Spec.Devices[0].Taints) != 0 ||
		s.Spec.Devices[0].AllowMultipleAllocations == nil || !*s.Spec.Devices[0].AllowMultipleAllocations ||
		quantity(s.Spec.Devices[0].Capacity["memory"]) != 1<<30 {
		t.Errorf("slice = %+v, want the pool and the devices with their capacities, attributes and sharing, no taints", s.Spec)
	}
}

func TestAResourceClaimKeepsOnlyTheDevicesOfItsAllocation(t *testing.T) {
	got, err := Transform(&resourcev1.ResourceClaim{
		Spec: resourcev1.ResourceClaimSpec{Devices: resourcev1.DeviceClaim{Requests: []resourcev1.DeviceRequest{{Name: "r"}}}},
		Status: resourcev1.ResourceClaimStatus{
			Allocation: &resourcev1.AllocationResult{Devices: resourcev1.DeviceAllocationResult{
				Results: []resourcev1.DeviceRequestAllocationResult{{
					Request: "r", Driver: "gpu.nvidia.com", Pool: "node-a", Device: "gpu-0",
					ConsumedCapacity: map[resourcev1.QualifiedName]resource.Quantity{"memory": resource.MustParse("1Gi")},
				}},
				Config: []resourcev1.DeviceAllocationConfiguration{{}},
			}},
			ReservedFor: []resourcev1.ResourceClaimConsumerReference{{Name: "p"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := got.(*resourcev1.ResourceClaim)
	if len(c.Spec.Devices.Requests) != 0 || len(c.Status.ReservedFor) != 0 || len(c.Status.Allocation.Devices.Config) != 0 {
		t.Errorf("claim = %+v, want the devices of the allocation only", c)
	}
	res := c.Status.Allocation.Devices.Results
	if len(res) != 1 || res[0].Driver != "gpu.nvidia.com" || res[0].Pool != "node-a" || res[0].Device != "gpu-0" || res[0].Request != "" {
		t.Fatalf("results = %+v, want the driver, pool and device", res)
	}
	if q := res[0].ConsumedCapacity["memory"]; q.Value() != 1<<30 {
		t.Errorf("consumed memory = %d, want 1 GiB", q.Value())
	}
}

func quantity(c resourcev1.DeviceCapacity) int64 { return c.Value.Value() }
