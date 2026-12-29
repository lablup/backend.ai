package kubernetes_test

import (
	"errors"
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
	objects := dynamicfake.NewSimpleDynamicClient(k8sruntime.NewScheme())
	rt, err := kubernetes.New(t.Context(), kubernetes.Options{
		Client: k8sfake.NewClientset(), MetadataClient: metadatafake.NewSimpleMetadataClient(metadatafake.NewTestScheme()),
		DynamicClient: objects, Namespace: "bai-kernel",
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt, objects
}

func testAuth() gatewayauth.Auth {
	return gatewayauth.Auth{
		Gateway: "apps", Service: "manager-api", Port: 8080, Path: "/ext-authz", Token: testToken,
		AllowedOrigins: []string{"https://webui.example.com"},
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
	origins, _, _ := unstructured.NestedStringSlice(security, "spec", "cors", "allowOrigins")
	if len(origins) != 1 || origins[0] != "https://webui.example.com" {
		t.Errorf("origins = %v", origins)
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
	next.AllowedOrigins = nil
	applyAuth(t, rt, next)
	if tokenOf(t, objects) != string(next.Token) {
		t.Error("the token was not replaced")
	}
	if _, found, _ := unstructured.NestedMap(policy(t, objects, securityRes).Object, "spec", "cors"); found {
		t.Error("CORS stayed with no origin")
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
			objects.PrependReactor("create", trafficRes, func(k8stesting.Action) (bool, k8sruntime.Object, error) {
				return true, nil, failure
			})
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

func TestDeleteGatewayAuth(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	objects.ClearActions()
	if err := rt.DeleteGatewayAuth(t.Context(), "apps"); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, a := range objects.Actions() {
		order = append(order, a.GetResource().Resource)
	}
	if strings.Join(order, ",") != trafficRes+","+securityRes {
		t.Errorf("deleted %v, want the ClientTrafficPolicy first", order)
	}
	if err := rt.DeleteGatewayAuth(t.Context(), "apps"); err != nil {
		t.Errorf("delete of absent policies: %v", err)
	}
}

// setStatus writes the conditions a controller would on a policy of generation 2.
func setStatus(t *testing.T, objects *dynamicfake.FakeDynamicClient, resource string, conditions ...metav1.Condition) {
	t.Helper()
	obj := policy(t, objects, resource)
	obj.SetGeneration(2)
	list := make([]any, 0, len(conditions))
	for i := range conditions {
		c, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(&conditions[i])
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, c)
	}
	ancestors := []any{map[string]any{"conditions": list}}
	if err := unstructured.SetNestedSlice(obj.Object, ancestors, "status", "ancestors"); err != nil {
		t.Fatal(err)
	}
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
	tests := []struct {
		name              string
		security, traffic []metav1.Condition
		applied           bool
	}{
		{"both accepted", []metav1.Condition{accepted}, []metav1.Condition{accepted}, true},
		{"no conditions", nil, []metav1.Condition{accepted}, false},
		{"not accepted", []metav1.Condition{accepted}, []metav1.Condition{condition("Accepted", metav1.ConditionFalse, 2)}, false},
		{"earlier generation", []metav1.Condition{condition("Accepted", metav1.ConditionTrue, 1)}, []metav1.Condition{accepted}, false},
		{"overridden for a route", []metav1.Condition{accepted, condition("Overridden", metav1.ConditionTrue, 2)}, []metav1.Condition{accepted}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			applyAuth(t, rt, testAuth())
			setStatus(t, objects, securityRes, tt.security...)
			setStatus(t, objects, trafficRes, tt.traffic...)
			got, err := rt.ObserveGatewayAuth(t.Context(), "apps")
			if err != nil {
				t.Fatal(err)
			}
			if got.Applied != tt.applied || (got.Reason == "") != tt.applied {
				t.Errorf("status = %+v, want applied %v", got, tt.applied)
			}
		})
	}
	t.Run("a message of the ClientTrafficPolicy is left out", func(t *testing.T) {
		rt, objects := gatewayRuntime(t)
		applyAuth(t, rt, testAuth())
		refused := condition("Accepted", metav1.ConditionFalse, 2)
		refused.Message = "invalid value " + testToken
		setStatus(t, objects, securityRes, accepted)
		setStatus(t, objects, trafficRes, refused)
		got, err := rt.ObserveGatewayAuth(t.Context(), "apps")
		if err != nil || got.Applied || strings.Contains(got.Reason, testToken) {
			t.Errorf("applied = %v, token in the reason = %v, %v", got.Applied, strings.Contains(got.Reason, testToken), err)
		}
	})
	t.Run("absent", func(t *testing.T) {
		rt, _ := gatewayRuntime(t)
		got, err := rt.ObserveGatewayAuth(t.Context(), "apps")
		if err != nil || got.Applied || got.Reason == "" {
			t.Errorf("status = %+v, %v", got, err)
		}
	})
}
