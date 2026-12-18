package informer

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestTheCacheKeepsNoSecretDataAndNoManagedFields(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "s", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
		Data:       map[string][]byte{"k": []byte("v")}, StringData: map[string]string{"k": "v"},
	}
	got, err := Transform(secret)
	if err != nil {
		t.Fatal(err)
	}
	slim := got.(*corev1.Secret)
	if len(slim.Data) != 0 || len(slim.StringData) != 0 || len(slim.ManagedFields) != 0 || slim.Name != "s" {
		t.Errorf("secret = %+v, want the name only", slim)
	}
	pod, _ := Transform(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
		Spec:       corev1.PodSpec{NodeName: "n", Containers: []corev1.Container{{Name: "c"}}},
	})
	if p := pod.(*corev1.Pod); p.Spec.NodeName != "n" || len(p.Spec.Containers) != 0 || len(p.ManagedFields) != 0 {
		t.Errorf("pod = %+v, want the node and no containers", p.Spec)
	}
}

func TestAResourceSliceKeepsItsPoolAndTheNamesOfItsDevices(t *testing.T) {
	node := "n"
	got, err := Transform(&resourcev1.ResourceSlice{Spec: resourcev1.ResourceSliceSpec{
		Driver: "gpu.nvidia.com", NodeName: &node, Pool: resourcev1.ResourcePool{Name: "pool", Generation: 3, ResourceSliceCount: 2},
		Devices: []resourcev1.Device{{Name: "d0", Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{"a": {}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s := got.(*resourcev1.ResourceSlice)
	if s.Spec.Pool.Name != "pool" || s.Spec.Pool.Generation != 3 || len(s.Spec.Devices) != 1 || s.Spec.Devices[0].Attributes != nil {
		t.Errorf("slice = %+v, want the pool and the bare devices", s.Spec)
	}
}

func TestAnUnstructuredObjectKeepsItsMetadataOnly(t *testing.T) {
	group := &unstructured.Unstructured{}
	group.SetAPIVersion("scheduling.k8s.io/v1alpha2")
	group.SetKind("PodGroup")
	group.SetName("g")
	group.SetLabels(map[string]string{"k": "v"})
	group.SetManagedFields([]metav1.ManagedFieldsEntry{{Manager: "x"}})
	if err := unstructured.SetNestedField(group.Object, int64(2), "spec", "schedulingPolicy", "gang", "minCount"); err != nil {
		t.Fatal(err)
	}
	got, err := Transform(group)
	if err != nil {
		t.Fatal(err)
	}
	u := got.(*unstructured.Unstructured)
	if _, ok := u.Object["spec"]; ok || len(u.GetManagedFields()) != 0 || u.GetName() != "g" || u.GetLabels()["k"] != "v" {
		t.Errorf("object = %v, want the name and the labels without the spec and the managed fields", u.Object)
	}
	if _, ok := group.Object["spec"]; !ok {
		t.Error("the transform changed the object it was given")
	}
}
