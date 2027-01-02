package kubernetes

import (
	"fmt"

	"github.com/google/uuid"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kcache "k8s.io/client-go/tools/cache"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes/informer"
)

// listener is the functions of Runtime.Notify.
type listener struct {
	changed  func(entity.RuntimeID)
	resynced func()
}

// changeSources are the informers whose events change what an Observe answers.
type changeSources struct {
	pods, jobs, secrets, services kcache.SharedIndexInformer
}

// watch adds the event handlers that tell the changes to the informers, before they start.
func (l *listener) watch(s changeSources) error {
	for _, w := range []watched{
		{informer: s.pods, target: kernelOf, differs: podDiffers},
		{informer: s.jobs, target: kernelOf, differs: jobDiffers},
		// A kernel with no Pod is prepared when its environ Secret is there.
		{informer: s.secrets, target: kernelOfEnviron},
		// A network is there when its Service is.
		{informer: s.services, target: networkOf},
	} {
		if _, err := w.informer.AddEventHandler(informer.Handler(l.events(w))); err != nil {
			return fmt.Errorf("add the event handler of an informer: %w", err)
		}
	}
	return nil
}

// watched is an informer whose events change what an Observe answers.
type watched struct {
	informer kcache.SharedIndexInformer
	// target is what an object belongs to, false for an object that is not watched.
	target func(metav1.Object) (entity.RuntimeID, bool)
	// differs reports whether an update changes the report. Nil tells no update.
	differs func(before, after metav1.Object) bool
}

func (l *listener) events(w watched) informer.Events {
	return informer.Events{
		Tell: func(o metav1.Object) {
			if id, ok := w.target(o); ok {
				l.changed(id)
			}
		},
		Differs: w.differs,
	}
}

func kernelOf(o metav1.Object) (entity.RuntimeID, bool) {
	return labelledTarget(entity.KernelKind{}.FieldType(), o.GetLabels()[LabelKernel])
}

func kernelOfEnviron(o metav1.Object) (entity.RuntimeID, bool) {
	if o.GetLabels()[LabelKind] != KindEnviron {
		return entity.RuntimeID{}, false
	}
	return kernelOf(o)
}

func networkOf(o metav1.Object) (entity.RuntimeID, bool) {
	if o.GetLabels()[LabelKind] != KindNetwork {
		return entity.RuntimeID{}, false
	}
	return labelledTarget(network.Type(), o.GetLabels()[LabelNetwork])
}

func labelledTarget(t entity.Type, label string) (entity.RuntimeID, bool) {
	id, err := uuid.Parse(label)
	if err != nil {
		return entity.RuntimeID{}, false
	}
	return entity.RuntimeID{Type: t, UUID: id}, true
}

// seen is what an Observe reads from a Pod or a Job, comparable.
type seen struct {
	state      session.ObservedState
	exited     bool
	exitCode   int32
	waitReason string
	node       string
}

func seenOf(rep session.KernelReport, node string) seen {
	s := seen{state: rep.State, waitReason: rep.WaitReason, node: node}
	if rep.ExitCode != nil {
		s.exited, s.exitCode = true, *rep.ExitCode
	}
	return s
}

func podDiffers(before, after metav1.Object) bool {
	b, okb := before.(*corev1.Pod)
	a, oka := after.(*corev1.Pod)
	if !okb || !oka {
		return false
	}
	return seenOf(stateOfPod(session.KernelReport{}, b), b.Spec.NodeName) != seenOf(stateOfPod(session.KernelReport{}, a), a.Spec.NodeName)
}

func jobDiffers(before, after metav1.Object) bool {
	b, okb := before.(*batchv1.Job)
	a, oka := after.(*batchv1.Job)
	if !okb || !oka {
		return false
	}
	return seenOf(jobReport(session.KernelReport{}, b), "") != seenOf(jobReport(session.KernelReport{}, a), "")
}
