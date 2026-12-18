package informer

import (
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	schedulingv1beta1 "k8s.io/api/scheduling/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Transform drops what the runtime does not read before an object enters the cache: the managed
// fields of every object, the data of a Secret, the spec of everything but the node of a Pod, the
// capacity of the devices of a ResourceSlice, the images of a Node, and the spec and the status of
// an object the dynamic client lists (a v1alpha2 PodGroup).
func Transform(obj any) (any, error) {
	switch o := obj.(type) {
	case *corev1.Pod:
		return &corev1.Pod{ObjectMeta: slim(o.ObjectMeta), Spec: corev1.PodSpec{NodeName: o.Spec.NodeName}, Status: o.Status}, nil
	case *corev1.Secret:
		return &corev1.Secret{ObjectMeta: slim(o.ObjectMeta), Type: o.Type}, nil
	case *corev1.Service:
		return &corev1.Service{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *corev1.PersistentVolumeClaim:
		return &corev1.PersistentVolumeClaim{ObjectMeta: slim(o.ObjectMeta), Status: corev1.PersistentVolumeClaimStatus{Phase: o.Status.Phase}}, nil
	case *corev1.Node:
		return &corev1.Node{
			ObjectMeta: slim(o.ObjectMeta), Spec: corev1.NodeSpec{Unschedulable: o.Spec.Unschedulable},
			Status: corev1.NodeStatus{Conditions: o.Status.Conditions, Allocatable: o.Status.Allocatable, NodeInfo: o.Status.NodeInfo},
		}, nil
	case *batchv1.Job:
		return &batchv1.Job{ObjectMeta: slim(o.ObjectMeta), Status: o.Status}, nil
	case *resourcev1.ResourceClaim:
		return &resourcev1.ResourceClaim{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *schedulingv1beta1.PodGroup:
		return &schedulingv1beta1.PodGroup{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *unstructured.Unstructured:
		u := o.DeepCopy()
		u.SetManagedFields(nil)
		unstructured.RemoveNestedField(u.Object, "spec")
		unstructured.RemoveNestedField(u.Object, "status")
		return u, nil
	case *resourcev1.ResourceSlice:
		devices := make([]resourcev1.Device, len(o.Spec.Devices))
		for i, d := range o.Spec.Devices {
			devices[i] = resourcev1.Device{Name: d.Name}
		}
		return &resourcev1.ResourceSlice{ObjectMeta: slim(o.ObjectMeta), Spec: resourcev1.ResourceSliceSpec{Driver: o.Spec.Driver, Pool: o.Spec.Pool, NodeName: o.Spec.NodeName, Devices: devices}}, nil
	}
	return obj, nil
}

func slim(m metav1.ObjectMeta) metav1.ObjectMeta {
	m.ManagedFields = nil
	return m
}
