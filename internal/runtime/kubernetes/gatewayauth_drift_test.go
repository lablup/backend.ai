package kubernetes_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	envoygateway "github.com/envoyproxy/gateway"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/yaml"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

// updatePolicy changes the policy of the resource as a user of the cluster would.
func updatePolicy(t *testing.T, objects *dynamicfake.FakeDynamicClient, obj *unstructured.Unstructured) {
	t.Helper()
	gvr := obj.GroupVersionKind().GroupVersion().WithResource(strings.ToLower(strings.TrimSuffix(obj.GetKind(), "y")) + "ies")
	if _, err := objects.Resource(gvr).Namespace("bai-kernel").Update(t.Context(), obj, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

// writes counts the requests that change the cluster.
func writes(objects *dynamicfake.FakeDynamicClient) int {
	n := 0
	for _, a := range objects.Actions() {
		if verb := a.GetVerb(); verb != "get" && verb != "list" {
			n++
		}
	}
	return n
}

func TestApplyGatewayAuthRevertsAChangedSpec(t *testing.T) {
	changes := map[string]struct {
		resource string
		change   func(spec map[string]any)
	}{
		"fail open": {securityRes, func(spec map[string]any) {
			spec["extAuth"].(map[string]any)["failOpen"] = true
		}},
		"an added setting": {securityRes, func(spec map[string]any) {
			spec["authorization"] = map[string]any{"defaultAction": "Allow"}
		}},
		"no target": {trafficRes, func(spec map[string]any) { delete(spec, "targetRefs") }},
		"another token": {trafficRes, func(spec map[string]any) {
			set := map[string]any{"name": gatewayauth.TokenHeader, "value": "a-token-that-was-put-by-hand"}
			spec["headers"] = map[string]any{"earlyRequestHeaders": map[string]any{"set": []any{set}}}
		}},
	}
	for name, tt := range changes {
		t.Run(name, func(t *testing.T) {
			rt, objects := gatewayRuntime(t)
			applyAuth(t, rt, testAuth())
			obj := policy(t, objects, tt.resource)
			wanted := obj.DeepCopy().Object["spec"]
			tt.change(obj.Object["spec"].(map[string]any))
			updatePolicy(t, objects, obj)
			if name != "another token" {
				got, err := rt.ObserveGatewayAuth(t.Context(), testAuth())
				if err != nil || got.Applied || !strings.Contains(got.Reason, "changed") {
					t.Errorf("status = %+v, %v, want a changed spec", got, err)
				}
			}
			applyAuth(t, rt, testAuth())
			if !equalJSON(policy(t, objects, tt.resource).Object["spec"], wanted) {
				t.Error("the spec is not reverted")
			}
		})
	}
}

func equalJSON(a, b any) bool {
	left, _ := (&unstructured.Unstructured{Object: map[string]any{"spec": a}}).MarshalJSON()
	right, _ := (&unstructured.Unstructured{Object: map[string]any{"spec": b}}).MarshalJSON()
	return bytes.Equal(left, right)
}

// The API fills the defaults of the CRD into what is written. Those are no change.
func TestApplyGatewayAuthLeavesTheDefaultsOfTheAPI(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	for _, resource := range []string{securityRes, trafficRes} {
		obj := policy(t, objects, resource)
		spec := obj.Object["spec"].(map[string]any)
		written := obj.DeepCopy().Object["spec"]
		if ext, ok := spec["extAuth"].(map[string]any); ok {
			delete(ext, "failOpen")
			backend := ext["http"].(map[string]any)["backendRefs"].([]any)[0].(map[string]any)
			delete(backend, "group")
			delete(backend, "kind")
			delete(backend, "weight")
		}
		fillDefaults(crdSpec(t, obj.GetKind()), spec)
		if !equalJSON(spec, written) {
			t.Errorf("%s: the spec with the defaults of the API differs from the one written", resource)
		}
		updatePolicy(t, objects, obj)
	}
	objects.ClearActions()
	applyAuth(t, rt, testAuth())
	if n := writes(objects); n != 0 {
		t.Errorf("writes = %d, want none", n)
	}
}

// crdSpec is the schema of the spec of the kind in the CRDs of the Envoy Gateway version in use.
func crdSpec(t *testing.T, kind string) map[string]any {
	t.Helper()
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(envoygateway.GatewayCRDs), 4096)
	for {
		crd := map[string]any{}
		if err := decoder.Decode(&crd); errors.Is(err, io.EOF) {
			t.Fatalf("no CRD of %s", kind)
		} else if err != nil {
			t.Fatal(err)
		}
		if name, _, _ := unstructured.NestedString(crd, "spec", "names", "kind"); name != kind {
			continue
		}
		versions := crd["spec"].(map[string]any)["versions"].([]any)
		root := versions[0].(map[string]any)["schema"].(map[string]any)["openAPIV3Schema"].(map[string]any)
		return root["properties"].(map[string]any)["spec"].(map[string]any)
	}
}

// fillDefaults sets the defaults of the schema in the objects that are there, as the API does.
func fillDefaults(schema map[string]any, value any) {
	switch value := value.(type) {
	case []any:
		items, _ := schema["items"].(map[string]any)
		for _, v := range value {
			fillDefaults(items, v)
		}
	case map[string]any:
		properties, _ := schema["properties"].(map[string]any)
		for name, p := range properties {
			property := p.(map[string]any)
			if d, ok := property["default"]; ok && value[name] == nil {
				if f, isNumber := d.(float64); isNumber {
					d = int64(f)
				}
				value[name] = k8sruntime.DeepCopyJSONValue(d)
			}
			fillDefaults(property, value[name])
		}
	}
}

func TestApplyGatewayAuthKeepsTheTokenOutOfTheErrorOfAnUpdate(t *testing.T) {
	rt, objects := gatewayRuntime(t)
	applyAuth(t, rt, testAuth())
	next := testAuth()
	next.Token = "the-next-component-token"
	objects.PrependReactor("update", trafficRes, failWith(errors.New("connection reset at "+string(next.Token))))
	_, err := rt.ApplyGatewayAuth(t.Context(), next)
	if err == nil || strings.Contains(err.Error(), string(next.Token)) {
		t.Errorf("an error = %v, the token in it = %v", err != nil, err != nil && strings.Contains(err.Error(), string(next.Token)))
	}
}
