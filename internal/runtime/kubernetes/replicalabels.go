package kubernetes

// The labels of the objects of a replica group, besides those of labels.go.
const (
	// LabelRevision is the revision of the Pod template of a replica group.
	LabelRevision = "backend.ai/revision-id"
	// LabelWorkload is the id the logs and metrics of a Pod are queried by: the deployment id on
	// a replica.
	LabelWorkload = "backend.ai/workload-id"
)

// The values of LabelKind of a replica group. A replica Pod is not KindPod: it is no kernel.
const (
	KindDeployment = "deployment"
	KindReplica    = "replica"
	// KindReplicaSecret and KindClaimTemplate are the objects of one revision of a replica group.
	KindReplicaSecret = "replica-secret"
	KindClaimTemplate = "claim-template"
)

// The codes of a rejection of a replica group.
const (
	CodeNoAutoScale      = "auto_scale_unsupported"
	CodeNoMultiContainer = "multi_container_unsupported"
)

// deploymentName is the name of the Deployment of a replica group.
func deploymentName(group string) string { return "rg-" + group }

// replicaSecretName is the name of the Secret of one revision of a replica group.
func replicaSecretName(group, revision string) string { return "sec-" + group + "-" + revision }

// claimTemplateName is the name of the ResourceClaimTemplate of one revision of a replica group.
func claimTemplateName(group, revision string) string { return "gpu-" + group + "-" + revision }
