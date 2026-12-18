package kubernetes

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// pullSecretObject is the pull Secret of a registry that holds the `.dockerconfigjson` data.
func pullSecretObject(ns, registry string, data []byte) (*corev1.Secret, error) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: pullName(registry), Namespace: ns, Labels: map[string]string{
			LabelManaged: "true", LabelKind: KindPullKey, LabelRegistry: registry,
		}},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{corev1.DockerConfigJsonKey: data},
	}
	return stamp(secret)
}

// syncLoop runs until ctx ends and, every Options.PullSecretSyncPeriod, reconciles the pull
// Secrets: it deletes those of the registries that have no credential any more (or are deleted)
// and updates those whose credential changed. A failure is logged and tried again at the next
// period.
func (r *Runtime) syncLoop(ctx context.Context, l *listers) error {
	if r.opts.Registries == nil {
		<-ctx.Done()
		return nil
	}
	tick := time.NewTicker(r.opts.PullSecretSyncPeriod)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if err := r.syncPullSecrets(ctx, l); err != nil && ctx.Err() == nil {
				slog.Warn("sync the pull secrets of the kubernetes runtime", "error", err)
			}
		}
	}
}

// syncPullSecrets reconciles each pull Secret of the cache with the credential of its registry.
// It goes on after the failure of one and returns the first.
func (r *Runtime) syncPullSecrets(ctx context.Context, l *listers) error {
	ns := r.opts.Namespace
	secrets, err := l.secrets.Namespace(ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindPullKey}))
	if err != nil {
		return fmt.Errorf("list the pull secrets: %w", err)
	}
	var first error
	for _, s := range secrets {
		if err := r.syncPullSecret(ctx, s.Labels[LabelRegistry], s.Annotations[AnnotationHash]); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// syncPullSecret deletes the pull Secret of the registry when it has no credential, and replaces
// it when its hash is not the cached one.
func (r *Runtime) syncPullSecret(ctx context.Context, registry, hash string) error {
	ns := r.opts.Namespace
	id, err := uuid.Parse(registry)
	if err != nil {
		return nil
	}
	login, ok, err := r.opts.Registries.Login(ctx, entity.NewID[entity.ContainerRegistryKind](id))
	if err != nil {
		return fmt.Errorf("get the credential of the registry %s: %w", registry, err)
	}
	if !ok {
		return remove(ctx, r.limit, drop(r.client.CoreV1().Secrets(ns), pullName(registry)))
	}
	data, err := dockerConfigJSON(login)
	if err != nil {
		return fmt.Errorf("the credential of the registry %s: %w", registry, err)
	}
	secret, err := pullSecretObject(ns, registry, data)
	if err != nil {
		return err
	}
	if secret.Annotations[AnnotationHash] == hash {
		return nil
	}
	return upsert(ctx, r.limit, r.client.CoreV1().Secrets(ns), secret)
}
