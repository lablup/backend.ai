package kubernetes_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const (
	testToken   = "component-token-of-the-test"
	policyName  = "bai-auth-apps"
	securityRes = "securitypolicies"
	trafficRes  = "clienttrafficpolicies"
)

func gatewayRuntime(t *testing.T) (*kubernetes.Runtime, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	objects := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(k8sruntime.NewScheme(), map[schema.GroupVersionResource]string{
		routesResource(): "HTTPRouteList",
	})
	rt, err := kubernetes.New(t.Context(), kubernetes.Options{
		Client: k8sfake.NewClientset(), MetadataClient: metadatafake.NewSimpleMetadataClient(metadatafake.NewTestScheme()),
		DynamicClient: objects, Namespace: "bai-kernel",
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt, objects
}

func routesResource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: gwapiv1.GroupName, Version: gwapiv1.GroupVersion.Version, Resource: "httproutes"}
}

func testAuth() gatewayauth.Auth {
	return gatewayauth.Auth{
		Gateway: "apps", Service: "manager-api", Port: 8080, Path: "/ext-authz", Token: testToken,
	}
}

func applyAuth(t *testing.T, rt *kubernetes.Runtime, auth gatewayauth.Auth) {
	t.Helper()
	reply, err := rt.ApplyGatewayAuth(t.Context(), auth)
	if err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
}

func policy(t *testing.T, objects *dynamicfake.FakeDynamicClient, resource string) *unstructured.Unstructured {
	t.Helper()
	gvr := schema.GroupVersionResource{Group: "gateway.envoyproxy.io", Version: "v1alpha1", Resource: resource}
	got, err := objects.Resource(gvr).Namespace("bai-kernel").Get(t.Context(), policyName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get %s: %v", resource, err)
	}
	return got
}

func tokenOf(t *testing.T, objects *dynamicfake.FakeDynamicClient) string {
	t.Helper()
	set, _, err := unstructured.NestedSlice(policy(t, objects, trafficRes).Object, "spec", "headers", "earlyRequestHeaders", "set")
	if err != nil || len(set) != 1 {
		t.Fatalf("headers to set = %d, %v", len(set), err)
	}
	header, ok := set[0].(map[string]any)
	if !ok || header["name"] != gatewayauth.TokenHeader {
		t.Fatalf("the header set is not %s", gatewayauth.TokenHeader)
	}
	value, _ := header["value"].(string)
	return value
}

func TestApplyGatewayAuthWritesTheTwoPolicies(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	security := policy(t, objects, securityRes).Object
	if open, found, _ := unstructured.NestedBool(security, "spec", "extAuth", "failOpen"); !found || open {
		t.Error("failOpen is not false")
	}
	if path, _, _ := unstructured.NestedString(security, "spec", "extAuth", "http", "path"); path != "/ext-authz" {
		t.Errorf("path = %q", path)
	}
	headers, _, _ := unstructured.NestedStringSlice(security, "spec", "extAuth", "headersToExtAuth")
	if !strings.Contains(strings.Join(headers, ","), gatewayauth.TokenHeader) {
		t.Errorf("headersToExtAuth = %v, want the token header", headers)
	}
	// CORS is on the HTTPRoute: a Gateway CORS would answer the preflight of every origin.
	if _, found, _ := unstructured.NestedMap(security, "spec", "cors"); found {
		t.Error("the SecurityPolicy has CORS")
	}
	if tokenOf(t, objects) != testToken {
		t.Error("the ClientTrafficPolicy does not set the token")
	}
}

func TestApplyGatewayAuthTwiceAndAfterARotation(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	objects.ClearActions()
	applyAuth(t, rt, testAuth())
	for _, a := range objects.Actions() {
		if a.GetVerb() == "update" {
			t.Errorf("an unchanged policy was updated: %s", a.GetResource().Resource)
		}
	}
	next := testAuth()
	next.Token = "the-next-component-token"
	applyAuth(t, rt, next)
	if tokenOf(t, objects) != string(next.Token) {
		t.Error("the token was not replaced")
	}
}

func TestApplyGatewayAuthRejectsABadToken(t *testing.T) {
	for name, token := range map[string]gatewayauth.Token{"empty": "", "short": "short", "variable": "%REQ(host)%-aaaaaaaaaaaa"} {
		t.Run(name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			auth := testAuth()
			auth.Token = token
			reply, err := rt.ApplyGatewayAuth(t.Context(), auth)
			if err != nil || !reply.Rejected {
				t.Fatalf("reply = %+v, %v, want a rejection", reply, err)
			}
			if n := len(objects.Actions()); n != 0 {
				t.Errorf("requests = %d, want none", n)
			}
		})
	}
}

// An error of the kube API quotes an invalid value, and a failure of the second write leaves the
// first one for the next request.
func TestApplyGatewayAuthKeepsTheTokenOutOfTheErrors(t *testing.T) {
	invalid := apierrors.NewInvalid(schema.GroupKind{Kind: "ClientTrafficPolicy"}, policyName,
		field.ErrorList{field.Invalid(field.NewPath("spec"), testToken, "bad")})
	for name, failure := range map[string]error{"rejected": invalid, "retried": errors.New("connection reset at " + testToken)} {
		t.Run(name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			objects.PrependReactor("create", trafficRes, failWith(failure))
			reply, err := rt.ApplyGatewayAuth(t.Context(), testAuth())
			if (name == "rejected") != reply.Rejected || (name == "retried") != (err != nil) {
				t.Fatalf("reply rejected = %v, error = %v", reply.Rejected, err != nil)
			}
			said := reply.Message
			if err != nil {
				said += err.Error()
			}
			if strings.Contains(said, testToken) {
				t.Error("the error shows the token")
			}
			policy(t, objects, securityRes)
		})
	}
}

// failWith is a reaction that handles a request with the error. A literal of the reaction has three
// results, which the resultcount analyzer refuses.
func failWith(err error) k8stesting.ReactionFunc {
	reaction := reflect.TypeOf(k8stesting.ReactionFunc(nil))
	fn := reflect.MakeFunc(reaction, func([]reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(true), reflect.Zero(reaction.Out(1)), reflect.ValueOf(&err).Elem()}
	})
	return fn.Interface().(k8stesting.ReactionFunc)
}

func TestDeleteGatewayAuth(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	objects.ClearActions()
	deletion := gatewayauth.Deletion{Gateway: "apps"}
	if removal, err := rt.DeleteGatewayAuth(t.Context(), deletion); err != nil || !removal.Deleted() {
		t.Fatalf("removal = %+v, %v", removal, err)
	}
	var order []string
	for _, a := range objects.Actions() {
		if a.GetVerb() == "delete" {
			order = append(order, a.GetResource().Resource)
		}
	}
	if strings.Join(order, ",") != trafficRes+","+securityRes {
		t.Errorf("deleted %v, want the ClientTrafficPolicy first", order)
	}
	if removal, err := rt.DeleteGatewayAuth(t.Context(), deletion); err != nil || !removal.Deleted() {
		t.Errorf("delete of absent policies: %+v, %v", removal, err)
	}
}

// ancestor is an entry of a policy status as Envoy Gateway writes it.
func ancestor(controller, gateway string, conditions ...metav1.Condition) gwapiv1.PolicyAncestorStatus {
	kind, namespace := gwapiv1.Kind("Gateway"), gwapiv1.Namespace("bai-kernel")
	return gwapiv1.PolicyAncestorStatus{
		AncestorRef:    gwapiv1.ParentReference{Kind: &kind, Namespace: &namespace, Name: gwapiv1.ObjectName(gateway)},
		ControllerName: gwapiv1.GatewayController(controller),
		Conditions:     conditions,
	}
}

func ours(conditions ...metav1.Condition) []gwapiv1.PolicyAncestorStatus {
	return []gwapiv1.PolicyAncestorStatus{ancestor("gateway.envoyproxy.io/gatewayclass-controller", "apps", conditions...)}
}

// setStatus writes the status a controller would on a policy of generation 2.
func setStatus(t *testing.T, objects *dynamicfake.FakeDynamicClient, resource string, ancestors []gwapiv1.PolicyAncestorStatus) {
	t.Helper()
	obj := policy(t, objects, resource)
	obj.SetGeneration(2)
	status, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(&gwapiv1.PolicyStatus{Ancestors: ancestors})
	if err != nil {
		t.Fatal(err)
	}
	obj.Object["status"] = status
	gvr := obj.GroupVersionKind().GroupVersion().WithResource(resource)
	if _, err := objects.Resource(gvr).Namespace("bai-kernel").Update(t.Context(), obj, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func condition(kind string, status metav1.ConditionStatus, generation int64) metav1.Condition {
	return metav1.Condition{Type: kind, Status: status, ObservedGeneration: generation, Reason: kind, Message: "m"}
}

func TestObserveGatewayAuth(t *testing.T) {
	accepted := condition("Accepted", metav1.ConditionTrue, 2)
	ok := ours(accepted)
	tests := []struct {
		name              string
		security, traffic []gwapiv1.PolicyAncestorStatus
		applied           bool
	}{
		{"both accepted", ok, ok, true},
		{"no status", nil, ok, false},
		{"no conditions", ours(), ok, false},
		{"not accepted", ok, ours(condition("Accepted", metav1.ConditionFalse, 2)), false},
		{"earlier generation", ours(condition("Accepted", metav1.ConditionTrue, 1)), ok, false},
		{"overridden for a route", ours(accepted, condition("Overridden", metav1.ConditionTrue, 2)), ok, false},
		{"merged for a route", ours(accepted, condition("Merged", metav1.ConditionTrue, 2)), ok, false},
		{"accepted for another Gateway", []gwapiv1.PolicyAncestorStatus{ancestor("gateway.envoyproxy.io/gatewayclass-controller", "other", accepted)}, ok, false},
		{"accepted by another controller", ok, []gwapiv1.PolicyAncestorStatus{ancestor("example.com/controller", "apps", accepted)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			applyAuth(t, rt, testAuth())
			setStatus(t, objects, securityRes, tt.security)
			setStatus(t, objects, trafficRes, tt.traffic)
			got, err := rt.ObserveGatewayAuth(t.Context(), testAuth())
			if err != nil {
				t.Fatal(err)
			}
			if got.Applied != tt.applied || (got.Reason == "") != tt.applied {
				t.Errorf("status = %+v, want applied %v", got, tt.applied)
			}
		})
	}
	// The API serves the reason: a message may quote the token or name an internal address.
	for _, resource := range []string{securityRes, trafficRes} {
		t.Run("a message is left out: "+resource, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			applyAuth(t, rt, testAuth())
			refused := condition("Accepted", metav1.ConditionFalse, 2)
			refused.Message = "invalid value " + testToken
			setStatus(t, objects, securityRes, ours(accepted))
			setStatus(t, objects, trafficRes, ours(accepted))
			setStatus(t, objects, resource, ours(refused))
			got, err := rt.ObserveGatewayAuth(t.Context(), testAuth())
			if err != nil || got.Applied || !strings.HasSuffix(got.Reason, ": Accepted") {
				t.Errorf("applied = %v, token in the reason = %v, %v", got.Applied, strings.Contains(got.Reason, testToken), err)
			}
		})
	}
	t.Run("absent", func(t *testing.T) {
		rt, _ := gatewayRuntime(t)
		got, err := rt.ObserveGatewayAuth(t.Context(), testAuth())
		if err != nil || got.Applied || got.Reason == "" {
			t.Errorf("status = %+v, %v", got, err)
		}
	})
}

// The route of a previous address keeps the settings of its Gateway until it is deleted, as one
// that is not of a public frontend.
func TestThePreviousRouteKeepsTheGatewayAuth(t *testing.T) {
	rt, _ := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	address := testAddress()
	address.Previous, address.Gateway = true, appaddress.Gateway{Name: "apps", Port: 443}
	if reply, err := rt.ApplyAppAddress(t.Context(), address); err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
	deletion := gatewayauth.Deletion{Gateway: "apps", PublicHosts: map[ingressfrontend.FrontendID]string{address.Frontend: address.Hostname}}
	removal, err := rt.DeleteGatewayAuth(t.Context(), deletion)
	name := "app-" + address.Frontend.String() + "-previous"
	if err != nil || removal.Deleted() || len(removal.Kept) != 1 || removal.Kept[0].Name != name {
		t.Fatalf("removal = %+v, %v, want %s kept", removal, err, name)
	}
	if err := rt.DeleteAppPreviousRoute(t.Context(), address.Frontend); err != nil {
		t.Fatal(err)
	}
	if removal, err = rt.DeleteGatewayAuth(t.Context(), deletion); err != nil || !removal.Deleted() {
		t.Fatalf("removal after the address is closed = %+v, %v", removal, err)
	}
}

// The route of a public frontend stays with the public host name alone.
func TestARouteOfAnotherHostThanThePublicOneKeepsTheGatewayAuth(t *testing.T) {
	rt, _ := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	address := testAddress()
	address.Gateway = appaddress.Gateway{Name: "apps", Port: 443}
	if reply, err := rt.ApplyAppAddress(t.Context(), address); err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
	for _, hosts := range []map[ingressfrontend.FrontendID]string{
		{address.Frontend: "app.other.example.com"}, {address.Frontend: ""}, nil,
	} {
		removal, err := rt.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps", PublicHosts: hosts})
		if err != nil || removal.Deleted() || len(removal.Kept) != 1 {
			t.Fatalf("removal with %v = %+v, %v, want the route kept", hosts, removal, err)
		}
	}
}

// A route with no host name takes every one, and a route with another beside the public one takes
// that too, so both keep the settings.
func TestARouteWithNoHostOrSeveralKeepsTheGatewayAuth(t *testing.T) {
	address := testAddress()
	address.Gateway = appaddress.Gateway{Name: "apps", Port: 443}
	for name, hosts := range map[string][]any{"none": nil, "several": {address.Hostname, "app.other.example.com"}} {
		t.Run(name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			applyAuth(t, rt, testAuth())
			if reply, err := rt.ApplyAppAddress(t.Context(), address); err != nil || reply.Rejected {
				t.Fatalf("apply: %+v, %v", reply, err)
			}
			routes := objects.Resource(routesResource()).Namespace("bai-kernel")
			list, err := routes.List(t.Context(), metav1.ListOptions{})
			if err != nil || len(list.Items) != 1 {
				t.Fatalf("routes = %+v, %v, want one", list, err)
			}
			route := &list.Items[0]
			if err := unstructured.SetNestedSlice(route.Object, hosts, "spec", "hostnames"); err != nil {
				t.Fatal(err)
			}
			if _, err := routes.Update(t.Context(), route, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			removal, err := rt.DeleteGatewayAuth(t.Context(), gatewayauth.Deletion{Gateway: "apps",
				PublicHosts: map[ingressfrontend.FrontendID]string{address.Frontend: address.Hostname}})
			if err != nil || removal.Deleted() || len(removal.Kept) != 1 {
				t.Fatalf("removal = %+v, %v, want the route kept", removal, err)
			}
		})
	}
}
