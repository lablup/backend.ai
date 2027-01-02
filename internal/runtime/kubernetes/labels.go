package kubernetes

// The labels and annotations of the objects the runtime creates.
const (
	LabelManaged = "backend.ai/managed"
	LabelKind    = "backend.ai/object-kind"
	LabelSession = "backend.ai/session-id"
	LabelKernel  = "backend.ai/kernel-id"
	LabelRole    = "backend.ai/kernel-role"
	LabelNetwork = "backend.ai/network-id"
	// LabelAgent and LabelResourceGroup are also on the Node of an agent (LabelNode).
	LabelAgent   = "backend.ai/agent-id"
	LabelProject = "backend.ai/project-id"
	// LabelSession, LabelKernel, LabelProject and the four labels below are the scope labels of the
	// metrics of a Pod.
	LabelDomain        = "backend.ai/domain-id"
	LabelUser          = "backend.ai/user-id"
	LabelDeployment    = "backend.ai/deployment-id"
	LabelResourceGroup = "backend.ai/resource-group-id"
	// LabelUnschedulable is "true" on the Node of an agent that takes no new work (LabelNode). The
	// Pod template of a replica excludes the nodes that have it.
	LabelUnschedulable = "backend.ai/unschedulable"
	LabelRegistry      = "backend.ai/registry-id"
	// LabelReplicaGroup and LabelReceiving are on the Pod of the main kernel of a replica, and the
	// first also on the Service of its group. LabelReceiving is there only while the replica
	// receives requests. The Pod template of a replica group has both, so whether a replica Pod
	// takes requests is its Ready alone.
	// LabelReplicaGroup is also on the Deployment of a replica group, which selects its Pods by it,
	// and on those Pods, on the Secret and the ResourceClaimTemplate of a revision and on the
	// claims that template makes. LabelKind tells a kernel Pod (KindPod) from a replica Pod (KindReplica).
	// The Service of the apps of a session has LabelSession and selects by LabelKernel.
	LabelReplicaGroup = "backend.ai/replica-group-id"
	LabelReceiving    = "backend.ai/receives-requests"
	// LabelFrontend is the ingress frontend of an HTTPRoute.
	LabelFrontend = "backend.ai/ingress-frontend-id"
	// LabelMainKernel is on the PodGroup and the NetworkPolicy of a session: the main kernel of the
	// last run that used the object.
	LabelMainKernel = "backend.ai/main-kernel-id"
	AnnotationHash  = "backend.ai/spec-hash"
	// AnnotationMetricsPort and AnnotationMetricsPath are the metrics endpoint of the application on
	// the Pod of the main kernel of a replica and on the Pods of a replica group. The Collector of the
	// node reads it at the Pod address (deploy/k8s/local/otel-collector-metrics.yaml).
	AnnotationMetricsPort = "backend.ai/metrics-port"
	AnnotationMetricsPath = "backend.ai/metrics-path"
	// AnnotationPrepared is the JSON of the objects an environ Secret stands for.
	AnnotationPrepared = "backend.ai/prepared"
	// AnnotationAppPorts is the JSON of the number of the Service port of each backend, on a
	// Service of apps.
	AnnotationAppPorts = "backend.ai/app-ports"
	// AnnotationAgent is the agent the last PrepareKernel of the kernel named. It is not part of
	// the hash of the environ Secret.
	AnnotationAgent = "backend.ai/agent"
	// AnnotationCreated marks an environ Secret whose Pod or Job CreateKernel has asked for.
	AnnotationCreated = "backend.ai/created"
)

// The values of LabelKind.
const (
	KindEnviron  = "environ"
	KindPullKey  = "pull-secret"
	KindClaim    = "resource-claim"
	KindPodGroup = "pod-group"
	KindPod      = "pod"
	KindJob      = "job"
	KindNetwork  = "network"
	// KindPolicy is a NetworkPolicy of the runtime.
	KindPolicy = "network-policy"
	// KindGatewayAuth is a policy of the authentication of a Gateway.
	KindGatewayAuth = "gateway-auth"
	// KindAppRoute and KindAppService are the objects of the address of an app.
	KindAppRoute   = "app-route"
	KindAppService = "app-service"
	containerName  = "kernel"
)

// The codes of a rejection.
const (
	CodeInvalid        = "invalid"
	CodeForbidden      = "forbidden"
	CodeSpecConflict   = "spec_conflict"
	CodeBadMount       = "bad_mount"
	CodeBadResource    = "bad_resource"
	CodeNoPodGroupAPI  = "no_pod_group_api"
	CodeNotFound       = "not_found"
	CodeTooLarge       = "too_large"
	CodeNoImageCommand = "no_image_command"
)

const managedSelector = LabelManaged + "=true"
