package kubernetes_test

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// authCluster is a runtime of Gateway authentication and the changes a test makes to its cluster.
type authCluster struct {
	auths environment.GatewayAuthRuntime
	// appRoute adds a route of an ingress frontend to the Gateway.
	appRoute func(t *testing.T, gateway appaddress.Gateway) ingressfrontend.FrontendID
	// otherRoute adds a route of the parent that Backend.AI did not make.
	otherRoute func(t *testing.T, name string, parent fake.Parent)
	// foreign puts a policy of the kind that Backend.AI did not make in place of the one of the
	// Gateway `apps`.
	foreign func(t *testing.T, kind string)
	// secured reports whether the SecurityPolicy of the Gateway `apps` is there.
	secured func(t *testing.T) bool
	// failRoutes makes the next listing of the routes fail.
	failRoutes func()
}

func newFrontend() ingressfrontend.FrontendID {
	return entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
}

func fakeCluster(*testing.T) authCluster {
	apps := fake.NewAppAddresses(fake.NewKernels())
	auths := fake.NewGatewayAuths(apps)
	return authCluster{
		auths: auths,
		appRoute: func(t *testing.T, gateway appaddress.Gateway) ingressfrontend.FrontendID {
			t.Helper()
			backend := entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
			frontend := newFrontend()
			reply, err := apps.ApplyAppAddress(t.Context(), appaddress.Address{
				Frontend: frontend, Gateway: gateway, Hostname: "app.example.com",
				Backend: backend, Backends: []appaddress.Backend{{ID: backend}},
				Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
			})
			if err != nil || reply.Rejected {
				t.Fatalf("apply the address: %+v, %v", reply, err)
			}
			return frontend
		},
		otherRoute: func(_ *testing.T, name string, parent fake.Parent) { auths.AddRoute(name, parent) },
		foreign:    func(_ *testing.T, kind string) { auths.SetForeign("apps", kind) },
		secured: func(*testing.T) bool {
			_, ok := auths.Settings("apps")
			return ok
		},
		failRoutes: func() { auths.FailNext(errors.New("no answer")) },
	}
}

func kubeCluster(t *testing.T) authCluster {
	t.Helper()
	rt, objects := gatewayRuntime(t)
	return authCluster{
		auths: rt,
		appRoute: func(t *testing.T, gateway appaddress.Gateway) ingressfrontend.FrontendID {
			t.Helper()
			frontend := newFrontend()
			parent := fake.Parent{Name: gateway.Name, Namespace: gateway.Namespace}
			createRoute(t, objects, routeObject("app-"+frontend.String(), parent, map[string]any{
				kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindAppRoute,
				kubernetes.LabelFrontend: frontend.String(),
			}))
			return frontend
		},
		otherRoute: func(t *testing.T, name string, parent fake.Parent) {
			t.Helper()
			createRoute(t, objects, routeObject(name, parent, map[string]any{}))
		},
		foreign: func(t *testing.T, kind string) {
			t.Helper()
			resource := securityRes
			if kind == "ClientTrafficPolicy" {
				resource = trafficRes
			}
			obj := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "gateway.envoyproxy.io/v1alpha1", "kind": kind,
				"metadata": map[string]any{"name": policyName, "namespace": "bai-kernel"},
			}}
			client := objects.Resource(egResource(resource)).Namespace("bai-kernel")
			if err := client.Delete(t.Context(), policyName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
			if _, err := client.Create(t.Context(), obj, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
		},
		secured: func(t *testing.T) bool {
			t.Helper()
			client := objects.Resource(egResource(securityRes)).Namespace("bai-kernel")
			_, err := client.Get(t.Context(), policyName, metav1.GetOptions{})
			if err != nil && !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
			return err == nil
		},
		failRoutes: func() { objects.PrependReactor("list", "httproutes", failWith(errors.New("no answer"))) },
	}
}

func egResource(resource string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "gateway.envoyproxy.io", Version: "v1alpha1", Resource: resource}
}

// routeObject is an HTTPRoute of the kernel namespace with the parent. A namespace of the parent
// is another one than the kernel namespace, and a Service is of the core group.
func routeObject(name string, parent fake.Parent, labels map[string]any) *unstructured.Unstructured {
	ref := map[string]any{"name": parent.Name}
	if parent.Kind != "" {
		ref["kind"] = parent.Kind
	}
	if parent.Kind == "Service" {
		ref["group"] = ""
	}
	if parent.Namespace != "" {
		ref["namespace"] = parent.Namespace
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute",
		"metadata": map[string]any{"name": name, "namespace": "bai-kernel", "labels": labels},
		"spec":     map[string]any{"parentRefs": []any{ref}},
	}}
}

func createRoute(t *testing.T, objects *dynamicfake.FakeDynamicClient, route *unstructured.Unstructured) {
	t.Helper()
	gvr := routesResource()
	if _, err := objects.Resource(gvr).Namespace("bai-kernel").Create(t.Context(), route, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (c authCluster) apply(t *testing.T, auth gatewayauth.Auth) gatewayauth.Reply {
	t.Helper()
	reply, err := c.auths.ApplyGatewayAuth(t.Context(), auth)
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

func (c authCluster) observe(t *testing.T, want gatewayauth.Auth) gatewayauth.Status {
	t.Helper()
	status, err := c.auths.ObserveGatewayAuth(t.Context(), want)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(status.Reason, testToken) {
		t.Fatal("the reason shows the token")
	}
	return status
}

func (c authCluster) delete(t *testing.T, public ...ingressfrontend.FrontendID) gatewayauth.Removal {
	t.Helper()
	removal, err := c.auths.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps", PublicFrontends: public})
	if err != nil {
		t.Fatal(err)
	}
	return removal
}

func (c authCluster) wantHash(t *testing.T, token gatewayauth.Token) {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	if got := c.observe(t, testAuth()).TokenHash; !slices.Equal(got, sum[:]) {
		t.Error("the hash is not the one of the token written")
	}
}

func (c authCluster) wantNoSettings(t *testing.T) {
	t.Helper()
	got := c.observe(t, testAuth())
	if got.Applied || got.TokenHash != nil || got.Reason == "" {
		t.Errorf("status = %+v, want no settings", got)
	}
}

func TestGatewayAuthContract(t *testing.T) {
	clusters := map[string]func(*testing.T) authCluster{"fake": fakeCluster, "kubernetes": kubeCluster}
	contracts := map[string]func(*testing.T, authCluster){
		"the settings are written and replaced": testAuthWritten,
		"a wanted spec that differs":            testAuthDiffers,
		"a bad token writes nothing":            testAuthBadToken,
		"routes keep the settings":              testAuthRoutes,
		"a failed listing deletes nothing":      testAuthFailedListing,
		"a SecurityPolicy of another maker":     testAuthForeignSecurity,
		"a ClientTrafficPolicy of another":      testAuthForeignTraffic,
		"a replaced policy is left":             testAuthReplaced,
		"routes of other parents":               testAuthParents,
	}
	for name, cluster := range clusters {
		for what, contract := range contracts {
			t.Run(name+"/"+what, func(t *testing.T) { contract(t, cluster(t)) })
		}
	}
}

func testAuthWritten(t *testing.T, c authCluster) {
	c.wantNoSettings(t)
	if reply := c.apply(t, testAuth()); reply.Rejected {
		t.Fatalf("reply = %+v", reply)
	}
	if got := c.observe(t, testAuth()); got.Applied || got.Reason == "" {
		t.Errorf("status before acceptance = %+v", got)
	}
	c.wantHash(t, testToken)
	next := testAuth()
	next.Token = "the-next-component-token"
	c.apply(t, next)
	c.wantHash(t, next.Token)
	if removal := c.delete(t); !removal.Deleted() {
		t.Errorf("removal = %+v", removal)
	}
	c.wantNoSettings(t)
}

func testAuthDiffers(t *testing.T, c authCluster) {
	c.apply(t, testAuth())
	want := testAuth()
	want.Path = "/another"
	if got := c.observe(t, want); got.Applied || !strings.Contains(got.Reason, "changed") {
		t.Errorf("status = %+v, want a changed spec", got)
	}
}

func testAuthBadToken(t *testing.T, c authCluster) {
	auth := testAuth()
	auth.Token = "short"
	if reply := c.apply(t, auth); !reply.Rejected {
		t.Error("not rejected")
	}
	c.wantNoSettings(t)
}

func testAuthRoutes(t *testing.T, c authCluster) {
	c.apply(t, testAuth())
	c.appRoute(t, appaddress.Gateway{Name: "another-gateway"})
	c.appRoute(t, appaddress.Gateway{Name: "apps", Namespace: "elsewhere"})
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	removal := c.delete(t)
	if len(removal.Kept) != 1 || removal.Kept[0].Frontend == nil || *removal.Kept[0].Frontend != public {
		t.Fatalf("removal = %+v, want the route of %s", removal, public)
	}
	c.wantHash(t, testToken)
	c.otherRoute(t, "by-hand", fake.Parent{Name: "apps"})
	removal = c.delete(t, public)
	if len(removal.Kept) != 1 || removal.Kept[0].Name != "by-hand" || removal.Kept[0].Frontend != nil {
		t.Fatalf("removal = %+v, want the route made by hand", removal)
	}
	c.wantHash(t, testToken)
}

func testAuthFailedListing(t *testing.T, c authCluster) {
	c.apply(t, testAuth())
	c.failRoutes()
	if _, err := c.auths.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps"}); err == nil {
		t.Fatal("no error")
	}
	c.wantHash(t, testToken)
}

// A policy of another maker, of either kind, keeps apply from writing and is not deleted.
func testAuthForeign(t *testing.T, c authCluster, kind string) {
	c.foreign(t, kind)
	if reply := c.apply(t, testAuth()); !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("reply = %+v, want a spec conflict", reply)
	}
	// Nothing of Backend.AI was written, so nothing is deleted.
	for range 2 {
		if removal := c.delete(t); !removal.Deleted() || !slices.Equal(removal.Foreign, []string{kind}) {
			t.Errorf("removal = %+v, want the %s left", removal, kind)
		}
	}
	if got := c.observe(t, testAuth()); got.Applied || got.TokenHash != nil {
		t.Errorf("status = %+v", got)
	}
}

func testAuthForeignSecurity(t *testing.T, c authCluster) {
	testAuthForeign(t, c, "SecurityPolicy")
}

func testAuthForeignTraffic(t *testing.T, c authCluster) {
	testAuthForeign(t, c, "ClientTrafficPolicy")
}

// The SecurityPolicy of Backend.AI is deleted when the ClientTrafficPolicy was replaced by
// another maker.
func testAuthReplaced(t *testing.T, c authCluster) {
	c.apply(t, testAuth())
	c.foreign(t, "ClientTrafficPolicy")
	foreign := []string{"ClientTrafficPolicy"}
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	if removal := c.delete(t); removal.Deleted() || !slices.Equal(removal.Foreign, foreign) || !c.secured(t) {
		t.Fatalf("removal = %+v, want the route kept", removal)
	}
	if removal := c.delete(t, public); !removal.Deleted() || !slices.Equal(removal.Foreign, foreign) || c.secured(t) {
		t.Fatalf("removal = %+v, want the ClientTrafficPolicy alone left", removal)
	}
	if got := c.observe(t, testAuth()); got.Applied || got.TokenHash != nil {
		t.Errorf("status = %+v", got)
	}
}

// A parent of another namespace or kind is not the Gateway; a ListenerSet may be one of it.
func testAuthParents(t *testing.T, c authCluster) {
	c.apply(t, testAuth())
	c.otherRoute(t, "elsewhere", fake.Parent{Name: "apps", Namespace: "elsewhere"})
	c.otherRoute(t, "mesh", fake.Parent{Kind: "Service", Name: "apps"})
	c.otherRoute(t, "listeners", fake.Parent{Kind: "ListenerSet", Name: "extra"})
	removal := c.delete(t)
	if len(removal.Kept) != 1 || removal.Kept[0].Name != "listeners" {
		t.Fatalf("removal = %+v, want the route of the ListenerSet", removal)
	}
	c.wantHash(t, testToken)
}

// The routes of the public frontends that are confirmed do not stop the deletion.
func TestDeleteGatewayAuthWithThePublicRoutes(t *testing.T) {
	c := kubeCluster(t)
	c.apply(t, testAuth())
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	if removal := c.delete(t, public); !removal.Deleted() {
		t.Fatalf("removal = %+v", removal)
	}
	c.wantNoSettings(t)
}
