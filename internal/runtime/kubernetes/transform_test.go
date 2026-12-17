package kubernetes

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTheCacheKeepsNoSecretDataAndNoManagedFields(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "s", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
		Data:       map[string][]byte{"k": []byte("v")}, StringData: map[string]string{"k": "v"},
	}
	got, err := transform(secret)
	if err != nil {
		t.Fatal(err)
	}
	slim := got.(*corev1.Secret)
	if len(slim.Data) != 0 || len(slim.StringData) != 0 || len(slim.ManagedFields) != 0 || slim.Name != "s" {
		t.Errorf("secret = %+v, want the name only", slim)
	}
	pod, _ := transform(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "x"}}},
		Spec:       corev1.PodSpec{NodeName: "n", Containers: []corev1.Container{{Name: "c"}}},
	})
	if p := pod.(*corev1.Pod); p.Spec.NodeName != "n" || len(p.Spec.Containers) != 0 || len(p.ManagedFields) != 0 {
		t.Errorf("pod = %+v, want the node and no containers", p.Spec)
	}
}
