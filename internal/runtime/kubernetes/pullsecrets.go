package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

// maintenance is the routine of Runtime.Maintenance.
type maintenance struct{ r *Runtime }

func (maintenance) Name() string { return "kubernetes-maintenance" }

func (m maintenance) Run(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	case <-m.r.cache.readyChan():
	}
	return m.r.syncLoop(ctx)
}

// syncLoop runs until ctx ends: it reconciles the pull Secrets and the base NetworkPolicies at
// once and then every Options.PullSecretSyncPeriod. It deletes the Secrets of the registries that
// have no credential any more (or are deleted) and updates those whose credential changed, and
// makes the base policies of the namespace, or deletes the policies of the runtime when the network
// isolation is off. A failure is logged and tried again at the next period. A period in which the
// watch has not listed the cluster does nothing.
func (r *Runtime) syncLoop(ctx context.Context) error {
	tick := time.NewTicker(r.opts.PullSecretSyncPeriod)
	defer tick.Stop()
	// idle holds the session policies that the last sync found with no kernel. A policy is
	// deleted when two syncs in a row find it so; no clock is read.
	var idle map[string]bool
	for {
		if l, err := r.cache.view(); err == nil {
			idle = r.sync(ctx, l, idle)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// sync is one round of syncLoop. It takes the idle session policies of the last round and returns
// those of this one.
func (r *Runtime) sync(ctx context.Context, l *listers, idle map[string]bool) map[string]bool {
	if r.opts.Registries != nil {
		if err := r.syncPullSecrets(ctx, l); err != nil && ctx.Err() == nil {
			slog.Warn("sync the pull secrets of the kubernetes runtime", "namespace", r.opts.Namespace,
				"environment", r.opts.EnvironmentName, "error", err)
		}
	}
	idle, err := r.syncPolicies(ctx, idle)
	if err != nil && ctx.Err() == nil {
		slog.Warn("sync the network policies of the kubernetes runtime", "namespace", r.opts.Namespace,
			"environment", r.opts.EnvironmentName, "error", err)
	}
	return idle
}

// syncPullSecrets reconciles each pull Secret of the cache with the credential of its registry.
// It goes on after the failure of one and returns the failures joined.
func (r *Runtime) syncPullSecrets(ctx context.Context, l *listers) error {
	ns := r.opts.Namespace
	secrets, err := l.secrets.Namespace(ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindPullKey}))
	if err != nil {
		return fmt.Errorf("list the pull secrets: %w", err)
	}
	var errs []error
	for _, s := range secrets {
		if err := r.syncPullSecret(ctx, s); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// syncPullSecret deletes the pull Secret of the registry when it has no credential, and replaces
// it when its hash is not the cached one.
func (r *Runtime) syncPullSecret(ctx context.Context, cached *metav1.PartialObjectMetadata) error {
	ns := r.opts.Namespace
	registry := cached.Labels[LabelRegistry]
	id, err := uuid.Parse(registry)
	if err != nil {
		slog.Debug("skip a pull secret whose registry label is not a UUID", "namespace", ns, "secret", cached.Name, "label", registry)
		return nil
	}
	login, ok, err := r.opts.Registries.Login(ctx, entity.NewID[entity.ContainerRegistryKind](id))
	if err != nil {
		return fmt.Errorf("get the credential of the registry %s: %w", registry, err)
	}
	if !ok {
		return r.deleteCached(ctx, cached)
	}
	data, err := dockerConfigJSON(login)
	if err != nil {
		return fmt.Errorf("the credential of the registry %s: %w", registry, err)
	}
	secret, err := pullSecretObject(ns, registry, data)
	if err != nil {
		return err
	}
	if secret.Annotations[AnnotationHash] == cached.Annotations[AnnotationHash] {
		return nil
	}
	return upsert(ctx, r.limit, r.client.CoreV1().Secrets(ns), secret)
}

// deleteCached deletes the Secret the cache holds, on the condition that the cluster still holds
// that one (its UID and resourceVersion): a Secret that PrepareKernel replaced since is a
// conflict, and the period is skipped. A prepare that finds the same hash after the credential
// came back changes nothing, so the Secret of that window can still be deleted; the next
// PrepareKernel creates it again.
func (r *Runtime) deleteCached(ctx context.Context, cached *metav1.PartialObjectMetadata) error {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	uid, rv := cached.UID, cached.ResourceVersion
	err = r.client.CoreV1().Secrets(r.opts.Namespace).Delete(ctx, cached.Name,
		metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}})
	if err == nil || apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
		return nil
	}
	return classify(err)
}
