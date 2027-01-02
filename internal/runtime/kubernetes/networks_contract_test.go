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
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"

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
		awaitBasePolicies(t, e)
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
					written := writtenName(a)
					if (a.GetResource().Resource == "services" && written == "n-"+name) ||
						(a.GetResource().Resource == "networkpolicies" && written == "np-"+name) {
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

// writtenName is the name of the object the action writes, "" for a read.
func writtenName(a clienttesting.Action) string {
	switch a := a.(type) {
	// An UpdateAction has the methods of a CreateAction, so updates match here too.
	case clienttesting.CreateAction:
		if o, ok := a.GetObject().(metav1.Object); ok {
			return o.GetName()
		}
	case clienttesting.PatchAction:
		return a.GetName()
	case clienttesting.DeleteAction:
		if a.GetVerb() == "delete" {
			return a.GetName()
		}
	}
	return ""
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
	svc.Spec.ClusterIP, svc.UID = "10.0.0.7", "compared"
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if reply, err := e.rt.Networks().Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	if svc, _ = objectsOfNetwork(t, e, r.ID.String()); svc.Spec.ClusterIP != corev1.ClusterIPNone {
		t.Errorf("cluster IP = %q, want headless", svc.Spec.ClusterIP)
	}
	var held []string
	for _, a := range e.client.Actions() {
		if del, ok := a.(clienttesting.DeleteAction); ok && a.GetVerb() == "delete" {
			if p := del.GetDeleteOptions().Preconditions; p != nil && p.UID != nil {
				held = append(held, string(*p.UID))
			}
		}
	}
	if !slices.Equal(held, []string{"compared"}) {
		t.Errorf("UID preconditions of the deletes = %v, want the compared Service", held)
	}
}

func TestApplyRejectsAServiceBackendAIDidNotMake(t *testing.T) {
	for name, clusterIP := range map[string]string{"headless": corev1.ClusterIPNone, "cluster IP": "10.0.0.7"} {
		t.Run(name, func(t *testing.T) {
			r := networkRequest(newID[entity.NetworkKind]())
			foreign := &corev1.Service{
				ObjectMeta: objectMeta("n-"+r.ID.String(), nil),
				Spec:       corev1.ServiceSpec{ClusterIP: clusterIP, Selector: map[string]string{"app": "other"}},
			}
			e := newEnv(t, nil, foreign)
			reply, err := e.rt.Networks().Apply(t.Context(), r)
			if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
				t.Fatalf("Apply = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeSpecConflict)
			}
			svc, _ := objectsOfNetwork(t, e, r.ID.String())
			if svc == nil || svc.Spec.ClusterIP != clusterIP || svc.Spec.Selector["app"] != "other" {
				t.Errorf("service = %+v, want it left as it is", svc)
			}
		})
	}
}

func TestApplyRestoresAServiceThatLostItsLabels(t *testing.T) {
	e := newEnv(t, nil)
	r := networkRequest(newID[entity.NetworkKind]())
	if _, err := e.rt.Networks().Apply(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	svc, _ := objectsOfNetwork(t, e, r.ID.String())
	svc.Labels = nil
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if reply, err := e.rt.Networks().Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	if svc, _ = objectsOfNetwork(t, e, r.ID.String()); svc.Labels[kubernetes.LabelManaged] != "true" {
		t.Errorf("labels = %v, want the managed label again", svc.Labels)
	}
}

func TestApplyOnAStaleCacheKeepsTheServiceMadeSince(t *testing.T) {
	r := networkRequest(newID[entity.NetworkKind]())
	name := "n-" + r.ID.String()
	labels := map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindNetwork}
	old := &corev1.Service{ObjectMeta: objectMeta(name, labels), Spec: corev1.ServiceSpec{ClusterIP: "10.0.0.7"}}
	old.UID = "old"
	e := newEnv(t, nil, old)
	// The watch delivers nothing, so the cache keeps what it listed.
	e.client.PrependWatchReactor("services", clienttesting.DefaultWatchReactor(watch.NewFake(), nil))
	e.start(t)
	services := e.client.CoreV1().Services(testNamespace)
	if err := services.Delete(t.Context(), name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	made := &corev1.Service{ObjectMeta: objectMeta(name, labels), Spec: corev1.ServiceSpec{ClusterIP: corev1.ClusterIPNone}}
	made.UID = "new"
	if _, err := services.Create(t.Context(), made, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.client.ClearActions()
	if reply, err := e.rt.Networks().Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	for _, a := range e.client.Actions() {
		if a.GetVerb() == "delete" {
			t.Errorf("deleted %s, want no delete", writtenName(a))
		}
	}
	if svc, _ := objectsOfNetwork(t, e, r.ID.String()); svc == nil || svc.UID != "new" {
		t.Errorf("service = %+v, want the one made since", svc)
	}
}

func TestApplyKeepsTheFieldsTheClusterFilled(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	r := networkRequest(newID[entity.NetworkKind]())
	name := r.ID.String()
	if _, err := e.rt.Networks().Apply(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	svc, _ := objectsOfNetwork(t, e, name)
	policy := corev1.IPFamilyPolicySingleStack
	svc.Spec.ClusterIPs = []string{corev1.ClusterIPNone}
	svc.Spec.IPFamilies = []corev1.IPFamily{corev1.IPv4Protocol}
	svc.Spec.IPFamilyPolicy = &policy
	svc.Labels["other"], svc.Annotations["other"] = "label", "annotation"
	svc.Spec.Selector = map[string]string{"changed": "true"}
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	settleNetwork(t, e, name)
	if reply, err := e.rt.Networks().Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	got, _ := objectsOfNetwork(t, e, name)
	if got.Spec.Selector[kubernetes.LabelNetwork] != name {
		t.Errorf("selector = %v, want the one of the network", got.Spec.Selector)
	}
	if len(got.Spec.ClusterIPs) != 1 || len(got.Spec.IPFamilies) != 1 || got.Spec.IPFamilyPolicy == nil {
		t.Errorf("spec = %+v, want the filled fields kept", got.Spec)
	}
	if got.Labels["other"] != "label" || got.Annotations["other"] != "annotation" {
		t.Errorf("labels = %v, annotations = %v, want those of others kept", got.Labels, got.Annotations)
	}
}
