package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// labelPatch is the merge patch of the labels of an object; a nil value removes the label.
type labelPatch struct {
	Metadata struct {
		Labels map[string]*string `json:"labels"`
	} `json:"metadata"`
}

// LabelReplica puts the replica group on the Pod of the main kernel of a replica, and the label
// for receiving requests on it or off it. A Pod of an earlier version gets them the same way.
// The labels are not in the spec hash, so CreateKernel succeeds on a labelled Pod. A Pod that is
// as wanted costs no write. An absent Pod is success for a replica that does not receive, and an
// error to retry for one that does.
func (r *Runtime) LabelReplica(ctx context.Context, replica appaddress.Replica) (appaddress.Reply, error) {
	return appReply(r.labelReplica(ctx, replica))
}

func (r *Runtime) labelReplica(ctx context.Context, replica appaddress.Replica) error {
	pods := r.client.CoreV1().Pods(r.opts.Namespace)
	pod, found, err := find[*corev1.Pod](ctx, r.limit, pods, replica.Kernel)
	if err != nil {
		return err
	}
	if !found {
		if replica.Receiving {
			return fmt.Errorf("the Pod of the kernel %s is not there", replica.Kernel)
		}
		return nil
	}
	if pod.Labels[LabelManaged] != "true" || pod.Labels[LabelKernel] != replica.Kernel {
		return foreignObject(replica.Kernel)
	}
	if role := pod.Labels[LabelRole]; replica.Receiving && role != sessiontemplate.MainRole {
		return rejected(CodeInvalid, "the Pod of the kernel "+replica.Kernel+" is not of a main kernel")
	}
	group := replica.Group.String()
	want := ""
	if replica.Receiving {
		want = "true"
	}
	value, labelled := pod.Labels[LabelReceiving]
	if pod.Labels[LabelReplicaGroup] == group && labelled == replica.Receiving && value == want {
		return nil
	}
	var body labelPatch
	body.Metadata.Labels = map[string]*string{LabelReplicaGroup: &group, LabelReceiving: nil}
	if replica.Receiving {
		body.Metadata.Labels[LabelReceiving] = &want
	}
	patch, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode the patch of the Pod: %w", err)
	}
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := pods.Patch(ctx, replica.Kernel, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return classify(err)
	}
	return nil
}
