package kubernetes_test

import (
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func collectorFile(content string) datasource.CollectorFile {
	return datasource.CollectorFile{Namespace: "logs", DaemonSet: "collector", Secret: "routes", Key: "config.yaml", Content: []byte(content)}
}

func collector(t *testing.T) *env {
	t.Helper()
	return newEnv(t, nil,
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "routes", Namespace: "logs"}},
		&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "collector", Namespace: "logs"}})
}

func (e *env) writes() []string {
	var out []string
	for _, a := range e.client.Actions() {
		if a.GetVerb() != "get" {
			out = append(out, a.GetVerb()+" "+a.GetResource().Resource)
		}
	}
	return out
}

func TestApplyCollectorFileWritesWhenTheContentDiffers(t *testing.T) {
	e := collector(t)
	apply := func(content string) datasource.CollectorWrite {
		t.Helper()
		e.client.ClearActions()
		out, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile(content))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	annotation := func() string {
		t.Helper()
		d, err := e.client.AppsV1().DaemonSets("logs").Get(t.Context(), "collector", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return d.Spec.Template.Annotations[kubernetes.AnnotationCollectorFile+"routes"]
	}
	if out := apply("pa55word-1"); !out.Secret || !out.Restart {
		t.Fatalf("first write = %+v", out)
	}
	first := annotation()
	if first == "" || strings.Contains(first, "pa55word") {
		t.Fatalf("annotation = %q", first)
	}
	if out := apply("pa55word-1"); out.Secret || out.Restart || len(e.writes()) != 0 {
		t.Fatalf("same content = %+v, writes %v", out, e.writes())
	}
	if out := apply("pa55word-2"); !out.Secret || !out.Restart || annotation() == first {
		t.Fatalf("changed content = %+v", out)
	}
	s, err := e.client.CoreV1().Secrets("logs").Get(t.Context(), "routes", metav1.GetOptions{})
	if err != nil || string(s.Data["config.yaml"]) != "pa55word-2" {
		t.Fatalf("secret = %v, %v", s, err)
	}
}

func TestApplyCollectorFileWritesTheAnnotationAfterItsFailure(t *testing.T) {
	e := collector(t)
	chain := e.client.ReactionChain
	e.client.PrependReactor("patch", "daemonsets", failWith(apierrors.NewServiceUnavailable("body: pa55word")))
	_, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("pa55word"))
	if err == nil || strings.Contains(err.Error(), "pa55word") {
		t.Fatalf("err = %v, want one without the content", err)
	}
	e.client.ReactionChain = chain
	out, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("pa55word"))
	if err != nil || out.Secret || !out.Restart {
		t.Fatalf("second call = %+v, %v", out, err)
	}
}

// A Secret another writer replaced restarts the Pods again when it is restored, as Pods that
// started in between read the other content.
func TestApplyCollectorFileRestartsAfterTheSecretWasReplaced(t *testing.T) {
	e := collector(t)
	if _, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("routes")); err != nil {
		t.Fatal(err)
	}
	secrets := e.client.CoreV1().Secrets("logs")
	replaced, err := secrets.Get(t.Context(), "routes", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	replaced.Data["config.yaml"], replaced.ResourceVersion = []byte("default"), "1000"
	if _, err := secrets.Update(t.Context(), replaced, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	out, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("routes"))
	if err != nil || !out.Secret || !out.Restart {
		t.Fatalf("restore = %+v, %v", out, err)
	}
}

func TestApplyCollectorFileWrapsAnErrorWithNoAnswer(t *testing.T) {
	e := collector(t)
	refused := errors.New("connection refused")
	e.client.PrependReactor("get", "secrets", failWith(refused))
	if _, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("x")); !errors.Is(err, refused) {
		t.Fatalf("err = %v, want %v", err, refused)
	}
}

func TestApplyCollectorFileWithoutTheCollectorOrThePermission(t *testing.T) {
	e := newEnv(t, nil)
	out, err := e.rt.ApplyCollectorFile(t.Context(), collectorFile("x"))
	if err != nil || out.Unavailable == "" || len(e.writes()) != 0 {
		t.Fatalf("no collector = %+v, %v, writes %v", out, err, e.writes())
	}
	e = collector(t)
	e.client.PrependReactor("get", "secrets", failWith(apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "routes", nil)))
	out, err = e.rt.ApplyCollectorFile(t.Context(), collectorFile("x"))
	if err != nil || !strings.HasSuffix(out.Unavailable, "forbidden") || len(e.writes()) != 0 {
		t.Fatalf("forbidden = %+v, %v, writes %v", out, err, e.writes())
	}
}
