package kubernetesenv

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

const (
	authToken        = "component-token-of-the-test"
	authPolicy       = "bai-auth-apps"
	securityPolicies = "securitypolicies"
	trafficPolicies  = "clienttrafficpolicies"
)

func authSettings() gatewayauth.Auth {
	return gatewayauth.Auth{Gateway: "apps", Service: "manager-api", Port: 8080, Path: "/ext-authz", Token: authToken}
}

// authCluster is the Gateway authentication of an Environment and the changes a test makes to the
// cluster behind it.
type authCluster struct {
	auths environment.GatewayAuthRuntime
	// namespace is the kernel namespace.
	namespace string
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

// appRouteHost is the host name of the routes of appRoute.
const appRouteHost = "app.example.com"

func newFrontend() ingressfrontend.FrontendID {
	return entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
}

func fakeAuthCluster(*testing.T) authCluster {
	e := environment.NewFakeEnvironment("cluster-a")
	apps, auths := e.AppAddress, e.GatewayAuth
	return authCluster{
		auths: e.GatewayAuths(), namespace: fake.KernelNamespace,
		appRoute: func(t *testing.T, gateway appaddress.Gateway) ingressfrontend.FrontendID {
			t.Helper()
			backend := entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
			frontend := newFrontend()
			reply, err := apps.ApplyAppAddress(t.Context(), appaddress.Address{
				Frontend: frontend, Gateway: gateway, Hostname: appRouteHost,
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

// kubernetesAuthCluster is the Environment the factory builds, on fake clientsets.
func kubernetesAuthCluster(t *testing.T) authCluster {
	t.Helper()
	o, err := Factory{Agents: node{}}.options(baseRegistration())
	if err != nil {
		t.Fatal(err)
	}
	objects := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{routes(): "HTTPRouteList"})
	o.Client, o.DynamicClient = k8sfake.NewClientset(), objects
	o.MetadataClient = metadatafake.NewSimpleMetadataClient(runtime.NewScheme())
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return authCluster{
		auths: newEnv(rt).GatewayAuths(), namespace: "bai",
		appRoute: func(t *testing.T, gateway appaddress.Gateway) ingressfrontend.FrontendID {
			t.Helper()
			frontend := newFrontend()
			parent := fake.Parent{Name: gateway.Name, Namespace: gateway.Namespace}
			route := routeObject("app-"+frontend.String(), parent, map[string]any{
				kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindAppRoute,
				kubernetes.LabelFrontend: frontend.String(),
			})
			if err := unstructured.SetNestedStringSlice(route.Object, []string{appRouteHost}, "spec", "hostnames"); err != nil {
				t.Fatal(err)
			}
			createRoute(t, objects, route)
			return frontend
		},
		otherRoute: func(t *testing.T, name string, parent fake.Parent) {
			t.Helper()
			createRoute(t, objects, routeObject(name, parent, map[string]any{}))
		},
		foreign: func(t *testing.T, kind string) {
			t.Helper()
			resource := securityPolicies
			if kind == "ClientTrafficPolicy" {
				resource = trafficPolicies
			}
			obj := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "gateway.envoyproxy.io/v1alpha1", "kind": kind,
				"metadata": map[string]any{"name": authPolicy, "namespace": "bai"},
			}}
			client := objects.Resource(egResource(resource)).Namespace("bai")
			if err := client.Delete(t.Context(), authPolicy, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
			if _, err := client.Create(t.Context(), obj, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
		},
		secured: func(t *testing.T) bool {
			t.Helper()
			client := objects.Resource(egResource(securityPolicies)).Namespace("bai")
			_, err := client.Get(t.Context(), authPolicy, metav1.GetOptions{})
			if err != nil && !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
			return err == nil
		},
		failRoutes: func() { objects.PrependReactor("list", "httproutes", failList(errors.New("no answer"))) },
	}
}

// failList is a reaction that fails a listing. A literal of the reaction has three results, which
// the resultcount analyzer refuses.
func failList(err error) k8stesting.ReactionFunc {
	reaction := reflect.TypeOf(k8stesting.ReactionFunc(nil))
	fn := reflect.MakeFunc(reaction, func([]reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(true), reflect.Zero(reaction.Out(1)), reflect.ValueOf(&err).Elem()}
	})
	return fn.Interface().(k8stesting.ReactionFunc)
}

func egResource(resource string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "gateway.envoyproxy.io", Version: "v1alpha1", Resource: resource}
}

// routeObject is an HTTPRoute of the kernel namespace with the parent. A Service is of the core
// group.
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
		"metadata": map[string]any{"name": name, "namespace": "bai", "labels": labels},
		"spec":     map[string]any{"parentRefs": []any{ref}},
	}}
}

func createRoute(t *testing.T, objects *dynamicfake.FakeDynamicClient, route *unstructured.Unstructured) {
	t.Helper()
	if _, err := objects.Resource(routes()).Namespace("bai").Create(t.Context(), route, metav1.CreateOptions{}); err != nil {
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
	if strings.Contains(status.Reason, authToken) {
		t.Fatal("the reason shows the token")
	}
	return status
}

func (c authCluster) delete(t *testing.T, public ...ingressfrontend.FrontendID) gatewayauth.Removal {
	t.Helper()
	hosts := map[ingressfrontend.FrontendID]string{}
	for _, frontend := range public {
		hosts[frontend] = appRouteHost
	}
	removal, err := c.auths.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps", PublicHosts: hosts})
	if err != nil {
		t.Fatal(err)
	}
	return removal
}

func (c authCluster) wantHash(t *testing.T, token gatewayauth.Token) {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	if got := c.observe(t, authSettings()).TokenHash; !slices.Equal(got, sum[:]) {
		t.Error("the hash is not the one of the token written")
	}
}

func (c authCluster) wantNoSettings(t *testing.T) {
	t.Helper()
	got := c.observe(t, authSettings())
	if got.Applied || got.TokenHash != nil || got.Reason == "" {
		t.Errorf("status = %+v, want no settings", got)
	}
}

// The Kubernetes runtime and the fake one keep the same rules.
func TestGatewayAuthRuntimesKeepTheSameRules(t *testing.T) {
	clusters := map[string]func(*testing.T) authCluster{"fake": fakeAuthCluster, "kubernetes": kubernetesAuthCluster}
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
		"public routes do not keep them":        testAuthPublicRoutes,
	}
	for name, cluster := range clusters {
		for what, contract := range contracts {
			t.Run(name+"/"+what, func(t *testing.T) { contract(t, cluster(t)) })
		}
	}
}

func testAuthWritten(t *testing.T, c authCluster) {
	c.wantNoSettings(t)
	if reply := c.apply(t, authSettings()); reply.Rejected {
		t.Fatalf("reply = %+v", reply)
	}
	if got := c.observe(t, authSettings()); got.Applied || got.Reason == "" || !got.Written {
		t.Errorf("status before acceptance = %+v", got)
	}
	c.wantHash(t, authToken)
	next := authSettings()
	next.Token = "the-next-component-token"
	c.apply(t, next)
	c.wantHash(t, next.Token)
	if removal := c.delete(t); !removal.Deleted() {
		t.Errorf("removal = %+v", removal)
	}
	c.wantNoSettings(t)
}

func testAuthDiffers(t *testing.T, c authCluster) {
	c.apply(t, authSettings())
	want := authSettings()
	want.Path = "/another"
	if got := c.observe(t, want); got.Applied || got.Written || !strings.Contains(got.Reason, "changed") {
		t.Errorf("status = %+v, want a changed spec", got)
	}
}

func testAuthBadToken(t *testing.T, c authCluster) {
	auth := authSettings()
	auth.Token = "short"
	if reply := c.apply(t, auth); !reply.Rejected {
		t.Error("not rejected")
	}
	c.wantNoSettings(t)
}

func testAuthRoutes(t *testing.T, c authCluster) {
	c.apply(t, authSettings())
	c.appRoute(t, appaddress.Gateway{Name: "another-gateway"})
	c.appRoute(t, appaddress.Gateway{Name: "apps", Namespace: "elsewhere"})
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	removal := c.delete(t)
	if len(removal.Kept) != 1 || removal.Kept[0].Frontend == nil || *removal.Kept[0].Frontend != public {
		t.Fatalf("removal = %+v, want the route of %s", removal, public)
	}
	c.wantHash(t, authToken)
	c.otherRoute(t, "by-hand", fake.Parent{Name: "apps"})
	removal = c.delete(t, public)
	if len(removal.Kept) != 1 || removal.Kept[0].Name != "by-hand" || removal.Kept[0].Frontend != nil {
		t.Fatalf("removal = %+v, want the route made by hand", removal)
	}
	c.wantHash(t, authToken)
}

func testAuthFailedListing(t *testing.T, c authCluster) {
	c.apply(t, authSettings())
	c.failRoutes()
	if _, err := c.auths.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps"}); err == nil {
		t.Fatal("no error")
	}
	c.wantHash(t, authToken)
}

// A policy of another maker, of either kind, keeps apply from writing and is not deleted.
func testAuthForeign(t *testing.T, c authCluster, kind string) {
	c.foreign(t, kind)
	if reply := c.apply(t, authSettings()); !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("reply = %+v, want a spec conflict", reply)
	}
	if kind == "ClientTrafficPolicy" && c.secured(t) {
		t.Error("the SecurityPolicy was written beside a ClientTrafficPolicy of another maker")
	}
	// Nothing of Backend.AI was written, so nothing is deleted.
	for range 2 {
		if removal := c.delete(t); !removal.Deleted() || !slices.Equal(removal.Foreign, []string{kind}) {
			t.Errorf("removal = %+v, want the %s left", removal, kind)
		}
	}
	if got := c.observe(t, authSettings()); got.Applied || got.Written || got.TokenHash != nil {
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
	c.apply(t, authSettings())
	c.foreign(t, "ClientTrafficPolicy")
	foreign := []string{"ClientTrafficPolicy"}
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	if removal := c.delete(t); removal.Deleted() || !slices.Equal(removal.Foreign, foreign) || !c.secured(t) {
		t.Fatalf("removal = %+v, want the route kept", removal)
	}
	if removal := c.delete(t, public); !removal.Deleted() || !slices.Equal(removal.Foreign, foreign) || c.secured(t) {
		t.Fatalf("removal = %+v, want the ClientTrafficPolicy alone left", removal)
	}
	if got := c.observe(t, authSettings()); got.Applied || got.TokenHash != nil {
		t.Errorf("status = %+v", got)
	}
}

// A parent of another namespace or kind is not the Gateway; a ListenerSet may be one of it.
func testAuthParents(t *testing.T, c authCluster) {
	c.apply(t, authSettings())
	c.otherRoute(t, "elsewhere", fake.Parent{Name: "apps", Namespace: "elsewhere"})
	c.otherRoute(t, "mesh", fake.Parent{Kind: "Service", Name: "apps"})
	c.otherRoute(t, "listeners", fake.Parent{Kind: "ListenerSet", Name: "extra"})
	removal := c.delete(t)
	if len(removal.Kept) != 1 || removal.Kept[0].Name != "listeners" {
		t.Fatalf("removal = %+v, want the route of the ListenerSet", removal)
	}
	c.wantHash(t, authToken)
	c.otherRoute(t, "named", fake.Parent{Name: "apps", Namespace: c.namespace})
	public := c.appRoute(t, appaddress.Gateway{Name: "apps", Namespace: c.namespace})
	removal = c.delete(t)
	if len(removal.Kept) != 3 {
		t.Fatalf("removal = %+v, want the routes that name the kernel namespace too", removal)
	}
	if removal = c.delete(t, public); len(removal.Kept) != 2 || removal.Kept[1].Name != "named" {
		t.Fatalf("removal = %+v, want the route made by hand", removal)
	}
}

// The routes of the public frontends that are confirmed do not stop the deletion.
func testAuthPublicRoutes(t *testing.T, c authCluster) {
	c.apply(t, authSettings())
	public := c.appRoute(t, appaddress.Gateway{Name: "apps"})
	if removal := c.delete(t, public); !removal.Deleted() {
		t.Fatalf("removal = %+v", removal)
	}
	c.wantNoSettings(t)
}
