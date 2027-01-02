package informer

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kcache "k8s.io/client-go/tools/cache"
)

// Events is what an informer tells about its objects.
type Events struct {
	// Tell takes an object that was added, deleted or changed.
	Tell func(metav1.Object)
	// Differs reports whether an update is a change. Nil tells no update.
	Differs func(before, after metav1.Object) bool
}

// Handler is the event handler of e. The objects of the first list are not told.
func Handler(e Events) kcache.ResourceEventHandlerDetailedFuncs {
	return kcache.ResourceEventHandlerDetailedFuncs{
		AddFunc: func(obj any, initial bool) {
			if !initial {
				e.tell(obj)
			}
		},
		UpdateFunc: func(before, after any) {
			if e.differs(before, after) {
				e.tell(after)
			}
		},
		DeleteFunc: e.tell,
	}
}

func (e Events) differs(before, after any) bool {
	if e.Differs == nil {
		return false
	}
	b, okb := before.(metav1.Object)
	a, oka := after.(metav1.Object)
	return okb && oka && e.Differs(b, a)
}

func (e Events) tell(obj any) {
	// A delete the watch missed carries the last object the cache held.
	if gone, ok := obj.(kcache.DeletedFinalStateUnknown); ok {
		obj = gone.Obj
	}
	if o, ok := obj.(metav1.Object); ok {
		e.Tell(o)
	}
}
