package kubernetes_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	k8sclient "k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8smetadata "k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const testNamespace = "kernels"

func newID[K entity.Kind]() entity.ID[K] { return entity.NewID[K](uuid.Must(uuid.NewV7())) }

// directory maps agents to nodes by two tables.
type directory struct {
	nodes  map[entity.AgentID]string
	agents map[string]entity.AgentID
}

func newDirectory() *directory {
	return &directory{nodes: map[entity.AgentID]string{}, agents: map[string]entity.AgentID{}}
}

func (d *directory) add(node string) entity.AgentID {
	id := newID[entity.AgentKind]()
	d.nodes[id], d.agents[node] = node, id
	return id
}

func (d *directory) NodeName(_ context.Context, id entity.AgentID) (string, bool, error) {
	n, ok := d.nodes[id]
	return n, ok, nil
}

func (d *directory) AgentID(_ context.Context, node string) (entity.AgentID, bool, error) {
	id, ok := d.agents[node]
	return id, ok, nil
}

// registries answers a credential for every registry.
type registries struct{}

func (registries) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	return containerregistry.Login{Host: "cr.example", Username: "u", Password: "p"}, true, nil
}

// env is a runtime on a fake cluster.
type env struct {
	rt     *kubernetes.Runtime
	client *k8sfake.Clientset
	dir    *directory
}

func newEnv(t *testing.T, mod func(*kubernetes.Options), objs ...k8sruntime.Object) *env {
	t.Helper()
	client := k8sfake.NewClientset(objs...)
	client.Resources = []*metav1.APIResourceList{{
		GroupVersion: "scheduling.k8s.io/v1beta1", APIResources: []metav1.APIResource{{Name: "podgroups"}},
	}}
	dir := newDirectory()
	o := kubernetes.Options{Client: client, MetadataClient: kubernetes.MetadataOf(client), Namespace: testNamespace, Directory: dir, Registries: registries{}}
	if mod != nil {
		mod(&o)
	}
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &env{rt: rt, client: client, dir: dir}
}

// start runs the watch routine and waits for the first list.
func (e *env) start(t *testing.T) {
	t.Helper()
	g, ctx := routine.NewGroup(t.Context())
	g.Go(e.rt.Routine())
	g.Go(e.rt.Maintenance())
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Errorf("watch routine: %v", err)
		}
	})
	select {
	case <-e.rt.Ready():
	case <-ctx.Done():
		t.Fatal("the cache did not sync")
	}
}

type kernelOpt func(*session.KernelRequest)

func newKernel(agent entity.AgentID, opts ...kernelOpt) session.KernelRequest {
	req := session.KernelRequest{
		Kernel: entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7())), SessionID: newID[entity.SessionKind](),
		AgentID: agent, Image: "cr.example/python:3.13", Architecture: "x86_64",
		Resources: []session.Slot{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "1073741824"}},
		Environ:   map[string]string{"FOO": "bar"}, ClusterSize: 1, ClusterRole: "main", ClusterIdx: 1, ClusterHostname: "main1",
	}
	req.Name = req.Kernel.String()
	for _, o := range opts {
		o(&req)
	}
	return req
}

// newRemoteEnv is a runtime on a client that talks to the handler over HTTP, for a failure the
// fake clientset cannot produce.
func newRemoteEnv(t *testing.T, h http.HandlerFunc, mods ...func(*kubernetes.Options)) *env {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newRemoteEnvAt(t, srv.URL, mods...)
}

func newRemoteEnvAt(t *testing.T, addr string, mods ...func(*kubernetes.Options)) *env {
	t.Helper()
	client, err := k8sclient.NewForConfig(&rest.Config{Host: addr})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := k8smetadata.NewForConfig(&rest.Config{Host: addr})
	if err != nil {
		t.Fatal(err)
	}
	dir := newDirectory()
	o := kubernetes.Options{Client: client, MetadataClient: meta, Namespace: testNamespace, Directory: dir, Registries: registries{}}
	for _, m := range mods {
		m(&o)
	}
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return &env{rt: rt, dir: dir}
}

// statusHandler answers every request with a failure Status.
func statusHandler(code int, reason metav1.StatusReason, message string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"}, Status: metav1.StatusFailure, Code: int32(code), Reason: reason, Message: message})
	}
}

// creates counts the create actions the client received.
func (e *env) creates() int {
	n := 0
	for _, a := range e.client.Actions() {
		if a.GetVerb() == "create" {
			n++
		}
	}
	return n
}

func (e *env) deletes() []clienttesting.DeleteAction {
	var out []clienttesting.DeleteAction
	for _, a := range e.client.Actions() {
		if d, ok := a.(clienttesting.DeleteAction); ok {
			out = append(out, d)
		}
	}
	return out
}

func objectMeta(name string, labels map[string]string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: testNamespace, Labels: labels}
}

func testNow() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC) }
