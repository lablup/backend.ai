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

func TestAResourceSliceKeepsItsPoolAndTheNamesAndCapacitiesOfItsDevices(t *testing.T) {
	node := "n"
	got, err := Transform(&resourcev1.ResourceSlice{Spec: resourcev1.ResourceSliceSpec{
		Driver: "gpu.nvidia.com", NodeName: &node, Pool: resourcev1.ResourcePool{Name: "pool", Generation: 3, ResourceSliceCount: 2},
		Devices: []resourcev1.Device{{
			Name: "d0", Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{"a": {}},
			Capacity: map[resourcev1.QualifiedName]resourcev1.DeviceCapacity{"memory": {Value: resource.MustParse("1Gi")}},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s := got.(*resourcev1.ResourceSlice)
	if s.Spec.Pool.Name != "pool" || s.Spec.Pool.Generation != 3 || len(s.Spec.Devices) != 1 || s.Spec.Devices[0].Attributes != nil ||
		quantity(s.Spec.Devices[0].Capacity["memory"]) != 1<<30 {
		t.Errorf("slice = %+v, want the pool, the devices without attributes and their capacities", s.Spec)
	}
}

func quantity(c resourcev1.DeviceCapacity) int64 { return c.Value.Value() }
