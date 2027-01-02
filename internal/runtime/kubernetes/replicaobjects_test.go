package kubernetes_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const (
	secretValue     = "s3cret-value"
	bootstrapScript = "echo s3cret-script"
	replicaPolicy   = "bai-replica-gateway"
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
	claimLabels := template.Spec.Labels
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

	policy, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Get(t.Context(), replicaPolicy, metav1.GetOptions{})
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
	for _, owned := range []metav1.Object{template, secret} {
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
		_, policyErr := e.client.NetworkingV1().NetworkPolicies(testNamespace).Get(t.Context(), replicaPolicy, metav1.GetOptions{})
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

func TestTheSyncRestoresTheDeletedPolicyOfTheReplicas(t *testing.T) {
	e := groupEnv(t, func(o *kubernetes.Options) { o.PullSecretSyncPeriod = 10 * time.Millisecond })
	applyGroup(t, e, newReplicaSpec())
	c := e.client.NetworkingV1().NetworkPolicies(testNamespace)
	e.start(t)
	if err := c.Delete(t.Context(), replicaPolicy, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the policy of the replicas is made again", func() bool {
		_, err := c.Get(t.Context(), replicaPolicy, metav1.GetOptions{})
		return err == nil
	})
}

func TestANewNameOfSecretEnvOfTheAppliedRevisionIsRejected(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	spec.Revisions[0].Container.SecretEnv = map[string]string{"TOKEN": secretValue, "ADDED": secretValue}
	e.client.ClearActions()
	reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec)
	if err != nil || !reply.Rejected || !strings.Contains(reply.Message, "ADDED") || strings.Contains(reply.Message, "s3cret") {
		t.Errorf("Apply = %+v, %v, want a rejection that names ADDED", reply, err)
	}
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes = %v, want none", w)
	}
}

func TestValuesTakenOutOfSecretEnvLeaveTheSecret(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	spec.Revisions[0].Container.SecretEnv = map[string]string{"TOKEN": secretValue}
	applyGroup(t, e, spec)
	spec.Revisions[0].Container.SecretEnv = nil
	applyGroup(t, e, spec)
	name, _ := objectsOf(spec)
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || len(secret.Data) != 0 {
		t.Errorf("the Secret keeps values: %v", err)
	}
}

func TestAnImageOfARegistryRefersToItsPullSecretWithNoCredential(t *testing.T) {
	e := groupEnv(t, func(o *kubernetes.Options) { o.Registries = nil })
	spec := newFullSpec()
	applyGroup(t, e, spec)
	want := "pull-" + spec.Revisions[0].Container.Image.Registry.String()
	if got := deploymentOf(t, e, spec.Group).Spec.Template.Spec.ImagePullSecrets; len(got) != 1 || got[0].Name != want {
		t.Errorf("pull secrets = %+v, want %s", got, want)
	}
}

func TestAnApplyMakesTheAbsentObjectsOfEveryRevision(t *testing.T) {
	e := groupEnv(t, nil)
	first := newFullSpec()
	next := retarget(first)
	next.Revisions = append(next.Revisions, first.Revisions[0])
	registry := newID[entity.ContainerRegistryKind]()
	next.Revisions[1].Container.Image.Registry = &registry
	applyGroup(t, e, next)
	_, claim := objectsOf(first)
	_, claimErr := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claim, metav1.GetOptions{})
	_, pullErr := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "pull-"+registry.String(), metav1.GetOptions{})
	if err := errors.Join(claimErr, pullErr); err != nil {
		t.Error(err)
	}
}

func TestTheObjectsOfAnUnusedRevisionAreDeleted(t *testing.T) {
	var none, one int32 = 0, 1
	for name, tc := range map[string]struct {
		replicas *int32
		pod      bool
		deleted  bool
	}{
		"a ReplicaSet that wants none": {replicas: &none, deleted: true},
		"a ReplicaSet that wants one":  {replicas: &one},
		"a Pod":                        {replicas: &none, pod: true},
	} {
		e := groupEnv(t, nil)
		first := newFullSpec()
		applyGroup(t, e, first)
		labels := deploymentOf(t, e, first.Group).Spec.Template.Labels
		set := &appsv1.ReplicaSet{ObjectMeta: objectMeta("rs", labels), Spec: appsv1.ReplicaSetSpec{Replicas: tc.replicas}}
		if _, err := e.client.AppsV1().ReplicaSets(testNamespace).Create(t.Context(), set, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		if tc.pod {
			pod := &corev1.Pod{ObjectMeta: objectMeta("pod", labels)}
			if _, err := e.client.CoreV1().Pods(testNamespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		next := retarget(first)
		applyGroup(t, e, next)
		applyGroup(t, e, next)
		secret, claim := objectsOf(first)
		_, secretErr := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), secret, metav1.GetOptions{})
		_, claimErr := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claim, metav1.GetOptions{})
		if apierrors.IsNotFound(secretErr) != tc.deleted || apierrors.IsNotFound(claimErr) != tc.deleted {
			t.Errorf("%s: %v, %v, want deleted %t", name, secretErr, claimErr, tc.deleted)
		}
	}
}

func TestObjectsOfAnEarlierDeploymentGetTheNewOwner(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	d := deploymentOf(t, e, spec.Group)
	d.UID = "new"
	if _, err := e.client.AppsV1().Deployments(testNamespace).Update(t.Context(), d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	applyGroup(t, e, spec)
	secretName, claimName := objectsOf(spec)
	secret, secretErr := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), secretName, metav1.GetOptions{})
	claim, claimErr := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claimName, metav1.GetOptions{})
	if err := errors.Join(secretErr, claimErr); err != nil {
		t.Fatal(err)
	}
	for _, owned := range []metav1.Object{secret, claim} {
		if o := owned.GetOwnerReferences(); len(o) != 1 || o[0].UID != "new" {
			t.Errorf("owners of %s = %+v, want the new Deployment", owned.GetName(), o)
		}
	}
}

func TestTheObjectsOfANewTargetComeBeforeItsTemplate(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	e.client.ClearActions()
	applyGroup(t, e, retarget(spec))
	var order []string
	for _, a := range writeActions(e) {
		if a.GetVerb() == "create" || a.GetVerb() == "patch" {
			order = append(order, a.GetVerb()+" "+a.GetResource().Resource)
		}
	}
	want := []string{"create secrets", "create resourceclaimtemplates", "patch deployments"}
	if !slices.Equal(order, want) {
		t.Errorf("writes = %v, want %v", order, want)
	}
}

func TestARevisionSecretThatWasNotCreatedIsCreatedByTheNextApply(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	// With no registry the only Secret is the one of the revision.
	spec.Revisions[0].Container.Image.Registry = nil
	e.client.PrependReactor("create", "secrets", failWith(errors.New("stopped")))
	if reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec); err == nil {
		t.Fatalf("Apply = %+v, want an error to retry", reply)
	}
	e.client.ReactionChain = e.client.ReactionChain[1:]
	applyGroup(t, e, spec)
	name, _ := objectsOf(spec)
	if _, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), name, metav1.GetOptions{}); err != nil {
		t.Error(err)
	}
}

// A first apply and one of a new revision that are rejected write nothing.
func TestARejectedApplyWritesNothing(t *testing.T) {
	type revision = replicagroup.RevisionSpec
	for name, tc := range map[string]struct {
		change func(*revision)
		code   string
	}{
		"a device condition": {func(r *revision) { r.Container.Devices.Model = &container.DeviceModel{} }, kubernetes.CodeBadResource},
		"a secret name": {func(r *revision) {
			r.Container.SecretEnv = map[string]string{"NOT A NAME": secretValue}
		}, kubernetes.CodeInvalid},
		"a mount":                  {func(r *revision) { r.Container.Mounts = []container.Mount{{}} }, kubernetes.CodeBadMount},
		"an image with no command": {func(r *revision) { r.Container.Start.ImageCommand = []string{} }, kubernetes.CodeNoImageCommand},
		"a command not saved":      {func(r *revision) { r.Container.Start.ImageCommand = nil }, kubernetes.CodeNoImageCommand},
	} {
		for _, applied := range []bool{false, true} {
			e := groupEnv(t, func(o *kubernetes.Options) { o.EntrypointImage = "cr.example/entrypoint:1" })
			spec := newFullSpec()
			spec.Revisions[0].Container.Start.ImageCommand = []string{"serve"}
			if applied {
				applyGroup(t, e, spec)
				spec = retarget(spec)
				devices := *spec.Revisions[0].Container.Devices
				spec.Revisions[0].Container.Devices = &devices
			}
			tc.change(&spec.Revisions[0])
			e.client.ClearActions()
			reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec)
			if err != nil || !reply.Rejected || reply.Code != tc.code {
				t.Errorf("%s, applied %t: Apply = %+v, %v, want the rejection %s", name, applied, reply, err, tc.code)
			}
			if w := writeActions(e); len(w) != 0 {
				t.Errorf("%s, applied %t: writes = %v, want none", name, applied, w)
			}
		}
	}
}

func TestAReplicaThatNeedsNoImageCommandIsApplied(t *testing.T) {
	for name, tc := range map[string]struct {
		options func(*kubernetes.Options)
		script  string
	}{
		"a startup script":    {options: withEntrypoint, script: "serve"},
		"no entrypoint image": {},
	} {
		e := groupEnv(t, tc.options)
		spec := newReplicaSpec()
		spec.Revisions[0].Container.Start.Script = tc.script
		reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec)
		if err != nil || reply.Rejected {
			t.Errorf("%s: Apply = %+v, %v, want success", name, reply, err)
		}
	}
}

func TestAnEarlierRevisionWithNoImageCommandDoesNotStopTheTarget(t *testing.T) {
	e := groupEnv(t, withEntrypoint)
	first := newReplicaSpec()
	next := retarget(first)
	next.Revisions[0].Container.Start.ImageCommand = []string{"serve"}
	next.Revisions = append(next.Revisions, first.Revisions[0])
	applyGroup(t, e, next)
}

func TestAnEntrypointImageSetLaterDoesNotRefuseTheAppliedRevision(t *testing.T) {
	before := groupEnv(t, nil)
	spec := newReplicaSpec()
	spec.Revisions[0].Container.SecretEnv = map[string]string{"TOKEN": secretValue}
	applyGroup(t, before, spec)
	d := deploymentOf(t, before, spec.Group)
	name, _ := objectsOf(spec)
	secret, err := before.client.CoreV1().Secrets(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	e := groupEnv(t, withEntrypoint, d, secret)
	spec.Revisions[0].Container.SecretEnv = map[string]string{"TOKEN": "rotated"}
	applyGroup(t, e, spec)
	secret, err = e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || string(secret.Data["TOKEN"]) != "rotated" {
		t.Errorf("the Secret is not updated: %v", err)
	}
	if encoded(t, deploymentOf(t, e, spec.Group)) != encoded(t, d) {
		t.Error("the Deployment changed")
	}
	reply, err := e.rt.ReplicaGroups().Apply(t.Context(), retarget(spec))
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNoImageCommand {
		t.Errorf("Apply of a new Target = %+v, %v, want the rejection %s", reply, err, kubernetes.CodeNoImageCommand)
	}
}

func TestARefusedEarlierRevisionDoesNotStopTheTarget(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*container.ContainerSpec)
		claim  bool
	}{
		"a mount":            {change: func(c *container.ContainerSpec) { c.Mounts = []container.Mount{{}} }, claim: true},
		"a device condition": {change: func(c *container.ContainerSpec) { c.Devices = &container.DeviceRequest{Count: 1} }},
	} {
		e := groupEnv(t, nil)
		first := newFullSpec()
		next := retarget(first)
		earlier := first.Revisions[0]
		tc.change(&earlier.Container)
		if !tc.claim {
			earlier.Container.Resources = nil
		}
		next.Revisions = append(next.Revisions, earlier)
		applyGroup(t, e, next)
		if got := deploymentOf(t, e, next.Group).Spec.Template.Labels[kubernetes.LabelRevision]; got != next.Target.String() {
			t.Errorf("%s: revision = %s, want %s", name, got, next.Target)
		}
		_, claim := objectsOf(first)
		_, err := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claim, metav1.GetOptions{})
		if (err == nil) != tc.claim {
			t.Errorf("%s: the claim template of the earlier revision: %v, want made %t", name, err, tc.claim)
		}
	}
}

func TestNothingIsDeletedBeforeTheControllerSawTheTemplate(t *testing.T) {
	e := groupEnv(t, nil)
	first := newFullSpec()
	applyGroup(t, e, first)
	next := retarget(first)
	applyGroup(t, e, next)
	if del := e.deletes(); len(del) != 0 {
		t.Errorf("deletes of the apply that patched = %v, want none", del)
	}
	d := deploymentOf(t, e, next.Group)
	d.Generation, d.Status.ObservedGeneration = 2, 1
	if _, err := e.client.AppsV1().Deployments(testNamespace).Update(t.Context(), d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	applyGroup(t, e, next)
	if del := e.deletes(); len(del) != 0 {
		t.Errorf("deletes with an unseen template = %v, want none", del)
	}
	d.Status.ObservedGeneration = 2
	if _, err := e.client.AppsV1().Deployments(testNamespace).Update(t.Context(), d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	applyGroup(t, e, next)
	if del := e.deletes(); len(del) != 2 {
		t.Errorf("deletes = %v, want the Secret and the claim template", del)
	}
}

func TestAFailedPolicyLeavesNoDeployment(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	e.client.PrependReactor("create", "networkpolicies", failWith(errors.New("stopped")))
	if reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec); err == nil {
		t.Fatalf("Apply = %+v, want an error to retry", reply)
	}
	_, err := e.client.AppsV1().Deployments(testNamespace).Get(t.Context(), "rg-"+spec.Group.String(), metav1.GetOptions{})
	if !apierrors.IsNotFound(err) {
		t.Errorf("the Deployment: %v, want absent", err)
	}
}

func TestAChangedValueOfTheAppliedRevisionUpdatesTheSecretOnly(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	template := encoded(t, deploymentOf(t, e, spec.Group))
	spec.Revisions[0].Container.SecretEnv = map[string]string{"TOKEN": "rotated"}
	applyGroup(t, e, spec)
	name, _ := objectsOf(spec)
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || string(secret.Data["TOKEN"]) != "rotated" {
		t.Errorf("the Secret is not updated: %v", err)
	}
	if encoded(t, deploymentOf(t, e, spec.Group)) != template {
		t.Error("the Deployment changed")
	}
}
