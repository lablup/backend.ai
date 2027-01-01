package informer

import (
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	resourcev1 "k8s.io/api/resource/v1"
	schedulingv1beta1 "k8s.io/api/scheduling/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Transform drops what the runtime does not read before an object enters the cache: the managed
// fields of every object, the spec of a Pod but the node and the HTTP readiness probes, the spec
// of a Service but the fields the runtime sets on the one of a network (the spec of a
// NetworkPolicy stays, to compare it with the wanted one), the fields of the devices of a
// ResourceSlice but the name, the capacity, the attributes and whether several claims can share
// it, the images of a Node, and the spec and status of a ResourceClaim but the devices of its
// allocation.
func Transform(obj any) (any, error) {
	switch o := obj.(type) {
	case *corev1.Pod:
		return &corev1.Pod{ObjectMeta: slim(o.ObjectMeta), Spec: corev1.PodSpec{NodeName: o.Spec.NodeName, Containers: probed(o.Spec.Containers)}, Status: o.Status}, nil
	case *metav1.PartialObjectMetadata:
		return &metav1.PartialObjectMetadata{TypeMeta: o.TypeMeta, ObjectMeta: slim(o.ObjectMeta)}, nil
	case *networkingv1.NetworkPolicy:
		return &networkingv1.NetworkPolicy{ObjectMeta: slim(o.ObjectMeta), Spec: o.Spec}, nil
	case *corev1.Service:
		return &corev1.Service{ObjectMeta: slim(o.ObjectMeta), Spec: corev1.ServiceSpec{
			ClusterIP: o.Spec.ClusterIP, PublishNotReadyAddresses: o.Spec.PublishNotReadyAddresses, Selector: o.Spec.Selector, Ports: o.Spec.Ports,
		}}, nil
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
		return &resourcev1.ResourceClaim{ObjectMeta: slim(o.ObjectMeta), Status: claimStatus(o.Status)}, nil
	case *schedulingv1beta1.PodGroup:
		return &schedulingv1beta1.PodGroup{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *resourcev1.ResourceSlice:
		devices := make([]resourcev1.Device, len(o.Spec.Devices))
		for i, d := range o.Spec.Devices {
			devices[i] = resourcev1.Device{Name: d.Name, Capacity: d.Capacity, Attributes: d.Attributes, AllowMultipleAllocations: d.AllowMultipleAllocations}
		}
		return &resourcev1.ResourceSlice{ObjectMeta: slim(o.ObjectMeta), Spec: resourcev1.ResourceSliceSpec{Driver: o.Spec.Driver, Pool: o.Spec.Pool, NodeName: o.Spec.NodeName, Devices: devices}}, nil
	}
	return obj, nil
}

// probed keeps the name and the probe of the containers with an HTTP readiness probe.
func probed(containers []corev1.Container) []corev1.Container {
	var out []corev1.Container
	for _, c := range containers {
		if c.ReadinessProbe != nil && c.ReadinessProbe.HTTPGet != nil {
			out = append(out, corev1.Container{Name: c.Name, ReadinessProbe: c.ReadinessProbe})
		}
	}
	return out
}

// claimStatus keeps the devices of the allocation and what each consumed.
func claimStatus(s resourcev1.ResourceClaimStatus) resourcev1.ResourceClaimStatus {
	if s.Allocation == nil {
		return resourcev1.ResourceClaimStatus{}
	}
	results := make([]resourcev1.DeviceRequestAllocationResult, len(s.Allocation.Devices.Results))
	for i, r := range s.Allocation.Devices.Results {
		results[i] = resourcev1.DeviceRequestAllocationResult{Driver: r.Driver, Pool: r.Pool, Device: r.Device, ConsumedCapacity: r.ConsumedCapacity}
	}
	return resourcev1.ResourceClaimStatus{Allocation: &resourcev1.AllocationResult{Devices: resourcev1.DeviceAllocationResult{Results: results}}}
}

func slim(m metav1.ObjectMeta) metav1.ObjectMeta {
	m.ManagedFields = nil
	return m
}
