package kubernetes_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const (
	secretValue     = "s3cret-value"
	bootstrapScript = "echo s3cret-script"
)

// withGPU asks for two whole devices of a model.
func withGPU(c *container.ContainerSpec) {
	c.Resources = append(slices.Clone(c.Resources), container.Resource{SlotName: "cuda.mem", Quantity: "0"})
	c.Devices = &container.DeviceRequest{Count: 2, MemoryBytes: 1 << 34, Model: &container.DeviceModel{
		Names: []container.DeviceModelName{{Driver: "gpu.nvidia.com", Name: "A100"}}, Unnamed: true,
	}}
}

// newFullSpec has a GPU, secrets, a bootstrap script and a registry with a credential.
func newFullSpec() replicagroup.ReplicaGroupSpec {
	spec := newReplicaSpec()
	registry := newID[entity.ContainerRegistryKind]()
	c := &spec.Revisions[0].Container
	withGPU(c)
	c.SecretEnv = map[string]string{"TOKEN": secretValue}
	c.Start.Bootstrap = bootstrapScript
	c.Image.Registry = &registry
	return spec
}

func objectsOf(spec replicagroup.ReplicaGroupSpec) (secret, claim string) {
	suffix := spec.Group.String() + "-" + spec.Target.String()
	return "sec-" + suffix, "gpu-" + suffix
}

func encoded[T metav1.Object](t *testing.T, obj T) string {
	t.Helper()
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheObjectsOfAReplicaGroup(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	secretName, claimName := objectsOf(spec)
	d := deploymentOf(t, e, spec.Group)
	pod := d.Spec.Template.Spec

	template, err := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claimName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// The cache takes only the claims with the managed label, and a generated claim is not one of
	// a kernel.
	claimLabels := template.Spec.ObjectMeta.Labels
	if claimLabels["backend.ai/managed"] != "true" || claimLabels[kubernetes.LabelKind] != "" || claimLabels[kubernetes.LabelKernel] != "" || claimLabels[kubernetes.LabelSession] != "" {
		t.Errorf("labels of the claims = %v", claimLabels)
	}
	reqs := template.Spec.Spec.Devices.Requests
	if len(reqs) != 1 || reqs[0].Exactly.Count != 2 || reqs[0].Exactly.AllocationMode != resourcev1.DeviceAllocationModeExactCount {
		t.Fatalf("requests = %+v, want two devices", reqs)
	}
	if got := reqs[0].Exactly.Selectors[0].CEL.Expression; !strings.Contains(got, `in ["A100"]) || !(`) || !strings.Contains(got, `"17179869184"`) {
		t.Errorf("selector = %s, want the memory and the model or no name", got)
	}
	if len(pod.ResourceClaims) != 1 || *pod.ResourceClaims[0].ResourceClaimTemplateName != claimName || len(pod.Containers[0].Resources.Claims) != 1 {
		t.Errorf("claims = %+v, want the template", pod.ResourceClaims)
	}

	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), secretName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(secret.Data["TOKEN"]) != secretValue || string(secret.Data["bootstrap.sh"]) != bootstrapScript {
		t.Errorf("secret keys = %d, want the token and the script", len(secret.Data))
	}
	ref := slices.IndexFunc(pod.Containers[0].Env, func(v corev1.EnvVar) bool { return v.Name == "TOKEN" })
	if ref < 0 || pod.Containers[0].Env[ref].ValueFrom.SecretKeyRef.Name != secretName {
		t.Errorf("env = %+v, want a reference", pod.Containers[0].Env)
	}
	if !slices.ContainsFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Secret != nil && v.Secret.SecretName == secretName }) {
		t.Errorf("volumes = %+v, want the script", pod.Volumes)
	}

	pull := "pull-" + spec.Revisions[0].Container.Image.Registry.String()
	if len(pod.ImagePullSecrets) != 1 || pod.ImagePullSecrets[0].Name != pull {
		t.Errorf("pull secrets = %+v, want %s", pod.ImagePullSecrets, pull)
	}
	pullObject, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), pull, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	policy, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Get(t.Context(), d.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range policy.Spec.PodSelector.MatchLabels {
		if d.Spec.Template.Labels[k] != v {
			t.Errorf("the policy does not select the replicas by %s", k)
		}
	}
	if len(policy.Spec.Ingress) != 1 || policy.Spec.Ingress[0].From[0].NamespaceSelector == nil {
		t.Errorf("ingress = %+v, want that of the gateway", policy.Spec.Ingress)
	}

	for _, text := range []string{encoded(t, d), encoded(t, template), encoded(t, policy)} {
		if strings.Contains(text, "s3cret") {
			t.Errorf("a secret value outside the Secret: %s", text)
		}
	}
	// The cluster deletes what the Deployment owns with it, and the pull Secret stays.
	for _, owned := range []metav1.Object{template, secret, policy} {
		if o := owned.GetOwnerReferences(); len(o) != 1 || o[0].Kind != "Deployment" || o[0].Name != d.Name {
			t.Errorf("owners of %s = %+v, want the Deployment", owned.GetName(), o)
		}
	}
	if len(pullObject.OwnerReferences) != 0 {
		t.Errorf("owners of the pull secret = %+v, want none", pullObject.OwnerReferences)
	}

	e.client.ClearActions()
	applyGroup(t, e, spec)
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes of the same content = %v, want none", w)
	}
	if err := e.rt.ReplicaGroups().Delete(t.Context(), spec.Group); err != nil {
		t.Fatal(err)
	}
	if del := e.deletes(); len(del) != 1 || del[0].GetResource().Resource != "deployments" {
		t.Errorf("deletes = %v, want that of the Deployment", del)
	}
}

func TestAnApplyThatStoppedIsFinishedByTheNext(t *testing.T) {
	for _, resource := range []string{"networkpolicies", "secrets", "resourceclaimtemplates"} {
		e := groupEnv(t, nil)
		spec := newFullSpec()
		e.client.PrependReactor("create", resource, failWith(errors.New("stopped")))
		if reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec); err == nil {
			t.Fatalf("%s: Apply = %+v, want an error to retry", resource, reply)
		}
		e.client.ReactionChain = e.client.ReactionChain[1:]
		applyGroup(t, e, spec)
		secretName, claimName := objectsOf(spec)
		_, secretErr := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), secretName, metav1.GetOptions{})
		_, claimErr := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claimName, metav1.GetOptions{})
		_, policyErr := e.client.NetworkingV1().NetworkPolicies(testNamespace).Get(t.Context(), "rg-"+spec.Group.String(), metav1.GetOptions{})
		if err := errors.Join(secretErr, claimErr, policyErr); err != nil {
			t.Errorf("%s: %v", resource, err)
		}
	}
}

func TestAnEarlierRevisionUsesItsObjectsAgain(t *testing.T) {
	e := groupEnv(t, nil)
	first := newFullSpec()
	applyGroup(t, e, first)

	next := retarget(first)
	next.Revisions = append(next.Revisions, first.Revisions[0])
	next.Revisions[1].Container.SecretEnv = map[string]string{"TOKEN": "rotated"}
	applyGroup(t, e, next)
	firstSecret, firstClaim := objectsOf(first)
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), firstSecret, metav1.GetOptions{})
	if err != nil || string(secret.Data["TOKEN"]) != "rotated" {
		t.Errorf("the Secret of the earlier revision is not updated: %v", err)
	}

	back := first
	back.Revisions = []replicagroup.RevisionSpec{next.Revisions[1]}
	applyGroup(t, e, back)
	d := deploymentOf(t, e, first.Group)
	pod := d.Spec.Template.Spec
	if *pod.ResourceClaims[0].ResourceClaimTemplateName != firstClaim || d.Spec.Template.Labels[kubernetes.LabelRevision] != first.Target.String() {
		t.Errorf("claims = %+v, want %s", pod.ResourceClaims, firstClaim)
	}
	if !strings.Contains(encoded(t, d), firstSecret) {
		t.Errorf("the template does not refer to %s", firstSecret)
	}
}

func TestAReplicaGroupWithoutNetworkIsolationHasNoPolicy(t *testing.T) {
	e := groupEnv(t, func(o *kubernetes.Options) { o.DisableNetworkIsolation = true })
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	list, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(list.Items) != 0 {
		t.Errorf("policies = %+v, %v, want none", list, err)
	}
}
