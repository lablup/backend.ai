package kubernetes_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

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
	l, ok := c.logins[id]
	return l, ok, nil
}

const syncPeriod = 5 * time.Millisecond

// eventually polls until the condition holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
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
	time.Sleep(20 * syncPeriod)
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
