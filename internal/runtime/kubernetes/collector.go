package kubernetes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/datasource"
)

// AnnotationCollectorFile is the prefix of the annotation of the Pod template of a Collector that
// holds the hash of a config file and the resourceVersion of its Secret, followed by the name of
// the Secret.
const AnnotationCollectorFile = "backend.ai/config-hash-"

// collectorSecretPatch is the merge patch of one key of a Secret.
type collectorSecretPatch struct {
	Data map[string][]byte `json:"data"`
}

// templateAnnotationPatch is the merge patch of the annotations of a Pod template.
type templateAnnotationPatch struct {
	Spec struct {
		Template struct {
			Metadata struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
		} `json:"template"`
	} `json:"spec"`
}

// ApplyCollectorFile writes the content to the key of the Secret when it differs, and then the
// hash of the content and the resourceVersion of the Secret to the annotation of the Pod template
// of the DaemonSet when it differs, so that a call after a failure of the second write does it. The
// resourceVersion restarts the Pods after another writer replaced the Secret, as Pods that started
// in between read that content. It reads and patches the two objects by
// their names alone. No error holds the text of the cluster, which may quote the content.
func (r *Runtime) ApplyCollectorFile(ctx context.Context, f datasource.CollectorFile) (datasource.CollectorWrite, error) {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return datasource.CollectorWrite{}, err
	}
	defer release()
	var out datasource.CollectorWrite
	secrets := r.client.CoreV1().Secrets(f.Namespace)
	daemonSets := r.client.AppsV1().DaemonSets(f.Namespace)
	secret, err := secrets.Get(ctx, f.Secret, metav1.GetOptions{})
	if err != nil {
		return collectorFailure(out, "read the Secret", err)
	}
	daemonSet, err := daemonSets.Get(ctx, f.DaemonSet, metav1.GetOptions{})
	if err != nil {
		return collectorFailure(out, "read the DaemonSet", err)
	}
	if !bytes.Equal(secret.Data[f.Key], f.Content) {
		patch, err := json.Marshal(collectorSecretPatch{Data: map[string][]byte{f.Key: f.Content}})
		if err != nil {
			return out, fmt.Errorf("encode the patch of the Secret: %w", err)
		}
		secret, err = secrets.Patch(ctx, f.Secret, types.MergePatchType, patch, metav1.PatchOptions{})
		if err != nil {
			return collectorFailure(out, "write the Secret", err)
		}
		out.Secret = true
	}
	sum := sha256.Sum256(f.Content)
	name, hash := AnnotationCollectorFile+f.Secret, hex.EncodeToString(sum[:])+"."+secret.ResourceVersion
	if daemonSet.Spec.Template.Annotations[name] == hash {
		return out, nil
	}
	var body templateAnnotationPatch
	body.Spec.Template.Metadata.Annotations = map[string]string{name: hash}
	patch, err := json.Marshal(body)
	if err != nil {
		return out, fmt.Errorf("encode the patch of the DaemonSet: %w", err)
	}
	if _, err := daemonSets.Patch(ctx, f.DaemonSet, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return collectorFailure(out, "write the DaemonSet", err)
	}
	out.Restart = true
	return out, nil
}

// collectorFailure is the result of a failed request: a missing object and a missing permission
// are Unavailable, any other answer of the API server holds its reason alone, and an error with no
// answer, such as a failed connection, is wrapped.
func collectorFailure(out datasource.CollectorWrite, what string, err error) (datasource.CollectorWrite, error) {
	switch {
	case apierrors.IsNotFound(err):
		out.Unavailable = what + ": not found"
		return out, nil
	case apierrors.IsForbidden(err):
		out.Unavailable = what + ": forbidden"
		return out, nil
	}
	reason := apierrors.ReasonForError(err)
	if _, answered := err.(apierrors.APIStatus); !answered && reason == metav1.StatusReasonUnknown {
		return out, fmt.Errorf("%s: %w", what, err)
	}
	return out, fmt.Errorf("%s: the request failed (reason %q)", what, reason)
}
