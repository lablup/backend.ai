package kubernetesenv

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// cluster is an Environment and what a test does to the cluster behind it.
type cluster struct {
	env environment.Environment
	// decide makes the cluster accept or refuse the route of the frontend.
	decide func(t *testing.T, frontend ingressfrontend.FrontendID, accepted bool)
	// run makes the Pod of a kernel of the role.
	run func(t *testing.T, kernel, role string)
	// requests counts the requests the cluster got, nil for the fake runtime.
	requests func() int
}

func routes() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
}

// kubernetesCluster is the Environment the factory builds, on fake clientsets.
func kubernetesCluster(t *testing.T) cluster {
	t.Helper()
	return kubernetesClusterWith(t)
}

// kubernetesClusterWith is kubernetesCluster with changed Options.
func kubernetesClusterWith(t *testing.T, mods ...func(*kubernetes.Options)) cluster {
	t.Helper()
	o, err := Factory{Agents: node{}}.options(baseRegistration())
	if err != nil {
		t.Fatal(err)
	}
	client := k8sfake.NewClientset()
	objects := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme())
	o.Client, o.DynamicClient = client, objects
	o.MetadataClient = metadatafake.NewSimpleMetadataClient(runtime.NewScheme())
	for _, mod := range mods {
		mod(&o)
	}
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	decide := func(t *testing.T, frontend ingressfrontend.FrontendID, accepted bool) {
		t.Helper()
		httpRoutes := objects.Resource(routes()).Namespace("bai")
		obj, err := httpRoutes.Get(t.Context(), "app-"+frontend.String(), metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		parents, _, err := unstructured.NestedSlice(obj.Object, "spec", "parentRefs")
		if err != nil {
			t.Fatal(err)
		}
		status := "False"
		if accepted {
			status = "True"
		}
		conditions := []any{}
		for _, kind := range []string{"Accepted", "ResolvedRefs"} {
			conditions = append(conditions, map[string]any{"type": kind, "status": status, "reason": "Decided", "observedGeneration": obj.GetGeneration()})
		}
		if err := unstructured.SetNestedSlice(obj.Object, []any{map[string]any{
			"parentRef": parents[0], "controllerName": "gateway.envoyproxy.io/gatewayclass-controller", "conditions": conditions,
		}}, "status", "parents"); err != nil {
			t.Fatal(err)
		}
		if _, err := httpRoutes.Update(t.Context(), obj, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, kernel, role string) {
		t.Helper()
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: kernel, Namespace: "bai", Labels: map[string]string{
			kubernetes.LabelManaged: "true", kubernetes.LabelKernel: kernel, kubernetes.LabelRole: role,
		}}}
		if _, err := client.CoreV1().Pods("bai").Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	requests := func() int { return len(client.Actions()) + len(objects.Actions()) }
	return cluster{env: newEnv(rt), decide: decide, run: run, requests: requests}
}

func fakeCluster() cluster {
	e := environment.NewFakeEnvironment("cluster-a")
	return cluster{
		env: e,
		decide: func(t *testing.T, frontend ingressfrontend.FrontendID, accepted bool) {
			t.Helper()
			status := appaddress.Status{State: appaddress.StateApplied}
			if !accepted {
				status = appaddress.Status{State: appaddress.StateRefused, Reason: "Decided"}
			}
			if err := e.AppAddress.SetStatus(frontend, status); err != nil {
				t.Fatal(err)
			}
		},
		run: func(t *testing.T, kernel, role string) {
			t.Helper()
			if _, err := e.Kernel.CreateKernel(t.Context(), session.KernelRequest{Name: kernel, ClusterRole: role}); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func appAddress() appaddress.Address {
	backend := appaddress.Backend{ID: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))}
	return appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())),
		Gateway:  appaddress.Gateway{Name: "apps", Port: 443}, Hostname: "model.apps.example.com",
		Backend: backend.ID, Backends: []appaddress.Backend{backend},
		Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	}
}

func apply(t *testing.T, apps environment.AppAddressRuntime, address appaddress.Address) appaddress.Reply {
	t.Helper()
	reply, err := apps.ApplyAppAddress(t.Context(), address)
	if err != nil {
		t.Fatalf("ApplyAppAddress: %v", err)
	}
	return reply
}

func wantState(t *testing.T, apps environment.AppAddressRuntime, frontend ingressfrontend.FrontendID, want appaddress.State) {
	t.Helper()
	got, err := apps.ObserveAppAddress(t.Context(), frontend)
	if err != nil || got.State != want || (got.Reason == "") != (want == appaddress.StateApplied) {
		t.Fatalf("ObserveAppAddress = %+v, %v, want %s", got, err, want)
	}
}

// The Kubernetes runtime and the fake one keep the same rules.
func TestAppAddressRuntimesKeepTheSameRules(t *testing.T) {
	clusters := map[string]func(t *testing.T) cluster{
		"fake":       func(*testing.T) cluster { return fakeCluster() },
		"kubernetes": kubernetesCluster,
	}
	for name, build := range clusters {
		t.Run(name, func(t *testing.T) {
			t.Run("address", func(t *testing.T) { testAddressRules(t, build(t)) })
			t.Run("replica", func(t *testing.T) { testReplicaRules(t, build(t)) })
		})
	}
}

func testAddressRules(t *testing.T, c cluster) {
	apps, address := c.env.AppAddresses(), appAddress()
	wantState(t, apps, address.Frontend, appaddress.StatePending)
	if err := apps.DeleteAppRoute(t.Context(), address.Frontend); err != nil {
		t.Fatalf("delete an absent route: %v", err)
	}
	if err := apps.DeleteAppServices(t.Context(), address.Groups); err != nil {
		t.Fatalf("delete absent Services: %v", err)
	}
	unknown := address
	unknown.Backend = entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
	if reply := apply(t, apps, unknown); !reply.Rejected || reply.Code != kubernetes.CodeInvalid {
		t.Fatalf("a backend that is not listed: %+v, want a rejection", reply)
	}
	if reply := apply(t, apps, address); reply.Rejected {
		t.Fatalf("reply = %+v", reply)
	}
	wantState(t, apps, address.Frontend, appaddress.StatePending)
	c.decide(t, address.Frontend, true)
	if reply := apply(t, apps, address); reply.Rejected {
		t.Fatalf("the same input: %+v", reply)
	}
	wantState(t, apps, address.Frontend, appaddress.StateApplied)
	// A change of a backend port changes the Services alone, so the route stays applied.
	moved := address
	moved.Backends = slices.Clone(address.Backends)
	moved.Backends[0].Port = new(int32(9100))
	if reply := apply(t, apps, moved); reply.Rejected {
		t.Fatalf("a changed backend port: %+v", reply)
	}
	wantState(t, apps, address.Frontend, appaddress.StateApplied)
	c.decide(t, address.Frontend, false)
	wantState(t, apps, address.Frontend, appaddress.StateRefused)
	for range 2 {
		if err := apps.DeleteAppRoute(t.Context(), address.Frontend); err != nil {
			t.Fatal(err)
		}
		if err := apps.DeleteAppServices(t.Context(), address.Groups); err != nil {
			t.Fatal(err)
		}
	}
	wantState(t, apps, address.Frontend, appaddress.StatePending)
}

func testReplicaRules(t *testing.T, c cluster) {
	apps := c.env.AppAddresses()
	replica := appaddress.Replica{Kernel: "main-kernel", Group: uuid.Must(uuid.NewV7())}
	if reply, err := apps.LabelReplica(t.Context(), replica); err != nil || reply.Rejected {
		t.Fatalf("an absent kernel that does not receive: %+v, %v", reply, err)
	}
	replica.Receiving = true
	if _, err := apps.LabelReplica(t.Context(), replica); err == nil {
		t.Fatal("an absent kernel that receives: want an error")
	}
	c.run(t, replica.Kernel, "main")
	c.run(t, "sub-kernel", "sub")
	for range 2 {
		if reply, err := apps.LabelReplica(t.Context(), replica); err != nil || reply.Rejected {
			t.Fatalf("the main kernel: %+v, %v", reply, err)
		}
	}
	sub := appaddress.Replica{Kernel: "sub-kernel", Group: replica.Group, Receiving: true}
	if reply, err := apps.LabelReplica(t.Context(), sub); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeInvalid {
		t.Fatalf("a kernel that is not main: %+v, %v, want a rejection", reply, err)
	}
}

// The addresses go to the cluster of the environment only.
func TestAppAddressesGoToTheClusterOfTheEnvironment(t *testing.T) {
	a, b := kubernetesCluster(t), kubernetesCluster(t)
	address := appAddress()
	if reply := apply(t, a.env.AppAddresses(), address); reply.Rejected {
		t.Fatalf("reply = %+v", reply)
	}
	if a.requests() == 0 || b.requests() != 0 {
		t.Errorf("requests = %d and %d of the other cluster, want some and none", a.requests(), b.requests())
	}
	// The route is in the namespace of the environment.
	a.decide(t, address.Frontend, true)
	wantState(t, a.env.AppAddresses(), address.Frontend, appaddress.StateApplied)
}
