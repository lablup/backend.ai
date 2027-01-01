package kubernetes_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/runtime/contracttest"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// heldNetwork is the settings of the objects of a network.
type heldNetwork struct {
	ServiceLabels map[string]string
	Service       *corev1.ServiceSpec
	PolicyLabels  map[string]string
	Policy        *networkingv1.NetworkPolicySpec
}

func objectsOfNetwork(t *testing.T, e *env, name string) (*corev1.Service, *networkingv1.NetworkPolicy) {
	t.Helper()
	svc, err := e.client.CoreV1().Services(testNamespace).Get(t.Context(), "n-"+name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		svc = nil
	} else if err != nil {
		t.Fatal(err)
	}
	policy, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Get(t.Context(), "np-"+name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		policy = nil
	} else if err != nil {
		t.Fatal(err)
	}
	return svc, policy
}

func TestNetworksContract(t *testing.T) {
	contracttest.Networks(t, func(t *testing.T) contracttest.NetworkEnvironment {
		e := newEnv(t, nil)
		e.start(t)
		return contracttest.NetworkEnvironment{
			Runtime:  e.rt.Networks(),
			Unsynced: newEnv(t, nil).rt.Networks(),
			Held: func(t *testing.T, name string) string {
				svc, policy := objectsOfNetwork(t, e, name)
				if svc == nil && policy == nil {
					return ""
				}
				var h heldNetwork
				if svc != nil {
					h.ServiceLabels, h.Service = svc.Labels, &svc.Spec
				}
				if policy != nil {
					h.PolicyLabels, h.Policy = policy.Labels, &policy.Spec
				}
				out, err := json.Marshal(h)
				if err != nil {
					t.Fatal(err)
				}
				return string(out)
			},
			Writes: func(_ *testing.T, name string) int {
				n := 0
				for _, a := range e.client.Actions() {
					if slices.Contains([]string{"create", "update", "patch", "delete"}, a.GetVerb()) &&
						slices.Contains([]string{"services", "networkpolicies"}, a.GetResource().Resource) {
						n++
					}
				}
				return n
			},
			Change: func(t *testing.T, r network.Request) {
				svc, policy := objectsOfNetwork(t, e, r.ID.String())
				svc.Spec.Selector = map[string]string{"changed": "true"}
				svc.Spec.PublishNotReadyAddresses = false
				if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
					t.Fatal(err)
				}
				policy.Spec.Ingress = nil
				if _, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Update(t.Context(), policy, metav1.UpdateOptions{}); err != nil {
					t.Fatal(err)
				}
			},
			Settle: func(t *testing.T, name string) { settleNetwork(t, e, name) },
		}
	})
}

// settleNetwork waits until the cache holds the objects of the network as the cluster does.
func settleNetwork(t *testing.T, e *env, name string) {
	t.Helper()
	svc, policy := objectsOfNetwork(t, e, name)
	deadline := time.After(10 * time.Second)
	for {
		cachedService, cachedPolicy := kubernetes.CachedNetwork(e.rt, name)
		sameService := (svc == nil) == (cachedService == nil) && (svc == nil || equality.Semantic.DeepEqual(svc.Spec.Selector, cachedService.Spec.Selector))
		samePolicy := (policy == nil) == (cachedPolicy == nil) && (policy == nil || equality.Semantic.DeepEqual(policy.Spec, cachedPolicy.Spec))
		if sameService && samePolicy {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("the cache did not see the network %s", name)
		case <-time.After(time.Millisecond):
		}
	}
}

func TestApplyMakesAServiceWithAClusterIPAgain(t *testing.T) {
	e := newEnv(t, nil)
	r := networkRequest(newID[entity.NetworkKind]())
	if _, err := e.rt.Networks().Apply(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	svc, _ := objectsOfNetwork(t, e, r.ID.String())
	svc.Spec.ClusterIP = "10.0.0.7"
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if reply, err := e.rt.Networks().Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	if svc, _ = objectsOfNetwork(t, e, r.ID.String()); svc.Spec.ClusterIP != corev1.ClusterIPNone {
		t.Errorf("cluster IP = %q, want headless", svc.Spec.ClusterIP)
	}
}
