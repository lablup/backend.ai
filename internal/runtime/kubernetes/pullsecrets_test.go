package kubernetes_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// credentials is a registry credential source the test changes while the runtime runs.
type credentials struct {
	mu     sync.Mutex
	logins map[entity.ContainerRegistryID]containerregistry.Login
	calls  int
}

func (c *credentials) called() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *credentials) set(id entity.ContainerRegistryID, l containerregistry.Login) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logins[id] = l
}

func (c *credentials) remove(id entity.ContainerRegistryID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.logins, id)
}

func (c *credentials) Login(_ context.Context, id entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	l, ok := c.logins[id]
	return l, ok, nil
}

const syncPeriod = 5 * time.Millisecond

// eventually polls until the condition holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), changeLimit)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out: %s", what)
		case <-tick.C:
		}
	}
}

// awaitSync waits until a whole sync has run after the call. count is the number of times a sync
// reached a step it takes once: the second step from now on belongs to a sync that began after the
// one of the first had ended.
func awaitSync(t *testing.T, count func() int) {
	t.Helper()
	before := count()
	eventually(t, "a sync runs to its end", func() bool { return count() >= before+2 })
}

func preparedWith(t *testing.T, creds *credentials) (*env, entity.ContainerRegistryID) {
	t.Helper()
	registry := newID[entity.ContainerRegistryKind]()
	creds.set(registry, containerregistry.Login{Host: "cr.example", Username: "u", Password: "old"})
	e := newEnv(t, func(o *kubernetes.Options) { o.Registries, o.PullSecretSyncPeriod = creds, syncPeriod })
	req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.RegistryID = &registry })
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	e.start(t)
	return e, registry
}

func pullSecretOf(e *env, registry entity.ContainerRegistryID) (*corev1.Secret, error) {
	return e.client.CoreV1().Secrets(testNamespace).Get(context.Background(), "pull-"+registry.String(), metav1.GetOptions{})
}

func TestTheSyncDeletesThePullSecretOfARegistryThatHasNoCredentialAnyMore(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, registry := preparedWith(t, creds)
	if _, err := pullSecretOf(e, registry); err != nil {
		t.Fatalf("pull secret after prepare: %v", err)
	}
	creds.remove(registry)
	eventually(t, "the pull secret of the registry without a credential is deleted", func() bool {
		_, err := pullSecretOf(e, registry)
		return apierrors.IsNotFound(err)
	})
	secrets, err := e.client.CoreV1().Secrets(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(secrets.Items) != 1 || !strings.HasPrefix(secrets.Items[0].Name, "env-") {
		t.Fatalf("secrets = %+v, %v, want only the environ secret of the kernel", secrets.Items, err)
	}
}

func TestTheSyncUpdatesThePullSecretWhenTheCredentialChanged(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, registry := preparedWith(t, creds)
	creds.set(registry, containerregistry.Login{Host: "cr.example", Username: "u", Password: "new"})
	eventually(t, "the pull secret holds the new password", func() bool {
		s, err := pullSecretOf(e, registry)
		return err == nil && strings.Contains(string(s.Data[corev1.DockerConfigJsonKey]), `"password":"new"`)
	})
}

func TestTheSyncLeavesAnUnchangedPullSecretAlone(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, _ := preparedWith(t, creds)
	awaitSync(t, creds.called)
	for _, a := range e.client.Actions() {
		if v := a.GetVerb(); (v == "update" || v == "delete") && a.GetResource().Resource == "secrets" {
			t.Fatalf("the sync did a %s of a secret although nothing changed", v)
		}
	}
}

func TestTheCacheListsTheSecretsAsMetadataOnly(t *testing.T) {
	var mu sync.Mutex
	var accepts []string
	var typed int
	e := newRemoteEnv(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/secrets") {
			mu.Lock()
			defer mu.Unlock()
			accepts = append(accepts, r.Header.Get("Accept"))
			if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
				typed++
			}
		}
		statusHandler(500, metav1.StatusReasonInternalError, "boom")(w, r)
	}, func(o *kubernetes.Options) { o.DisablePodGroups = true })
	g, _ := routine.NewGroup(t.Context())
	g.Go(e.rt.Routine())
	eventually(t, "the secrets are asked for", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(accepts) > 0
	})
	g.Stop()
	_ = g.Wait()
	mu.Lock()
	defer mu.Unlock()
	if typed != 0 {
		t.Errorf("%d requests for the secrets did not ask for the metadata only: %v", typed, accepts)
	}
}

// failing fails every Login.
type failing struct{ calls atomic.Int64 }

func (f *failing) called() int { return int(f.calls.Load()) }

func (f *failing) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	f.calls.Add(1)
	return containerregistry.Login{}, false, errors.New("the store is down")
}

func TestTheSyncChangesNothingWhenTheCredentialCannotBeRead(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, registry := preparedWith(t, creds)
	// the same runtime cannot change its source, so a second runtime reads the same cluster
	source := &failing{}
	broken := newEnv(t, func(o *kubernetes.Options) { o.Registries, o.PullSecretSyncPeriod = source, syncPeriod }, secretsOf(t, e)...)
	broken.start(t)
	awaitSync(t, source.called)
	if got := len(mutations(broken)); got != 0 {
		t.Fatalf("%d secret mutations although Login failed", got)
	}
	if _, err := pullSecretOf(broken, registry); err != nil {
		t.Fatalf("pull secret = %v, want it kept", err)
	}
}

func TestTheSyncMakesNoRequestWithoutRegistries(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, _ := preparedWith(t, creds)
	none := newEnv(t, func(o *kubernetes.Options) {
		o.Registries, o.PullSecretSyncPeriod, o.DisableNetworkIsolation = nil, syncPeriod, true
	}, secretsOf(t, e)...)
	none.start(t)
	// With the network isolation off, each sync lists the NetworkPolicies to delete them.
	awaitSync(t, func() int {
		n := 0
		for _, a := range none.client.Actions() {
			if a.GetVerb() == "list" && a.GetResource().Resource == "networkpolicies" {
				n++
			}
		}
		return n
	})
	for _, a := range none.client.Actions() {
		// the get with no resource is the discovery of the PodGroup API
		if v := a.GetVerb(); v != "list" && v != "watch" && a.GetResource().Resource != "resource" {
			t.Fatalf("the runtime without registries did a %s: %+v", v, a)
		}
	}
}

func TestTheSyncDeletesOnlyTheSecretTheCacheHolds(t *testing.T) {
	creds := &credentials{logins: map[entity.ContainerRegistryID]containerregistry.Login{}}
	e, registry := preparedWith(t, creds)
	creds.remove(registry)
	eventually(t, "the pull secret is deleted", func() bool {
		_, err := pullSecretOf(e, registry)
		return apierrors.IsNotFound(err)
	})
	for _, d := range e.deletes() {
		if d.GetName() == "pull-"+registry.String() {
			p := d.GetDeleteOptions().Preconditions
			if p == nil || p.UID == nil || p.ResourceVersion == nil {
				t.Fatalf("the delete of the pull secret has no UID and resourceVersion precondition: %+v", p)
			}
			return
		}
	}
	t.Fatal("no delete of the pull secret")
}

func secretsOf(t *testing.T, e *env) []k8sruntime.Object {
	t.Helper()
	list, err := e.client.CoreV1().Secrets(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []k8sruntime.Object
	for i := range list.Items {
		out = append(out, &list.Items[i])
	}
	return out
}

// mutations returns the update and delete actions on secrets.
func mutations(e *env) []string {
	var out []string
	for _, a := range e.client.Actions() {
		if v := a.GetVerb(); (v == "update" || v == "delete") && a.GetResource().Resource == "secrets" {
			out = append(out, v)
		}
	}
	return out
}
