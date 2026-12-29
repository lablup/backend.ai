package kubernetes_test

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func withRevisionPorts(r *session.KernelRequest) { r.RevisionPorts = []int32{8000, 9000} }

func TestThePodDeclaresTheRevisionPortsAndNamesTheFirst(t *testing.T) {
	if errs := validation.IsValidPortName(kubernetes.ServicePortName); len(errs) > 0 {
		t.Fatalf("%q is not a port name: %v", kubernetes.ServicePortName, errs)
	}
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), withRevisionPorts, func(r *session.KernelRequest) { r.PreopenPorts = []int32{9000, 7000} })
	want := []corev1.ContainerPort{{Name: kubernetes.ServicePortName, ContainerPort: 8000}, {ContainerPort: 9000}, {ContainerPort: 7000}}
	if got := createdPod(t, e, req).Spec.Containers[0].Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("ports = %+v, want %+v", got, want)
	}
}

func TestTheJobTemplateDeclaresTheRevisionPorts(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), batch, withRevisionPorts)
	prepareAndCreate(t, e, req)
	job, err := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []corev1.ContainerPort{{Name: kubernetes.ServicePortName, ContainerPort: 8000}, {ContainerPort: 9000}}
	if got := job.Spec.Template.Spec.Containers[0].Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("ports = %+v, want %+v", got, want)
	}
}

// A Pod or Job made without the revision ports, as an earlier version did, is kept by a repeated
// CreateKernel that has them.
func TestAnObjectMadeWithoutTheRevisionPortsIsNotAConflict(t *testing.T) {
	for name, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			old := newKernel(e.dir.add("node-a"), kind, func(r *session.KernelRequest) {
				r.PreopenPorts = []int32{8000}
				r.DomainID = newID[entity.DomainKind]()
			})
			prepareAndCreate(t, e, old)
			again := old
			withRevisionPorts(&again)
			for range 2 {
				if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
					t.Fatalf("CreateKernel with revision ports = %+v, %v, want accepted", reply, err)
				}
			}
			again.Image += "-other"
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
				t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
			}
		})
	}
}
