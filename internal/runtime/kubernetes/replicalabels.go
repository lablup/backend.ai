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
)

// The codes of a rejection of a replica group.
const (
	CodeNoAutoScale          = "auto_scale_unsupported"
	CodeNoMultiContainer     = "multi_container_unsupported"
	CodeNoReplicaGPU         = "replica_gpu_unsupported"
	CodeNoReplicaSecret      = "replica_secret_unsupported"
	CodeNoReplicaRegistryKey = "replica_registry_credential_unsupported"
)

// deploymentName is the name of the Deployment of a replica group.
func deploymentName(group string) string { return "rg-" + group }
