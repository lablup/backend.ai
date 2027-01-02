package informer

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kcache "k8s.io/client-go/tools/cache"
)

func TestAHandlerTellsTheChangesAfterTheFirstList(t *testing.T) {
	pod := func(name string) *corev1.Pod { return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name}} }
	var told []string
	h := Handler(Events{Tell: func(o metav1.Object) { told = append(told, o.GetName()) }})
	h.AddFunc(pod("listed"), true)
	h.AddFunc(pod("added"), false)
	h.UpdateFunc(pod("a"), pod("updated"))
	h.DeleteFunc(pod("deleted"))
	// A delete the watch missed tells the last object the cache held.
	h.DeleteFunc(kcache.DeletedFinalStateUnknown{Obj: pod("missed")})
	h.DeleteFunc(kcache.DeletedFinalStateUnknown{Obj: "not an object"})
	if want := []string{"added", "deleted", "missed"}; !slices.Equal(told, want) {
		t.Fatalf("told %v, want %v", told, want)
	}
}
