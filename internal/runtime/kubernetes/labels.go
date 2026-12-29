package kubernetes

// The labels and annotations of the objects the runtime creates.
const (
	LabelManaged = "backend.ai/managed"
	LabelKind    = "backend.ai/object-kind"
	LabelSession = "backend.ai/session-id"
	LabelKernel  = "backend.ai/kernel-id"
	LabelRole    = "backend.ai/kernel-role"
	LabelNetwork = "backend.ai/network-id"
	LabelProject = "backend.ai/project-id"
	// LabelSession, LabelKernel, LabelProject and the four labels below are the scope labels of the
	// metrics of a Pod.
	LabelDomain        = "backend.ai/domain-id"
	LabelUser          = "backend.ai/user-id"
	LabelDeployment    = "backend.ai/deployment-id"
	LabelResourceGroup = "backend.ai/resource-group-id"
	LabelRegistry      = "backend.ai/registry-id"
	// LabelKernelPrefix is put before the id of a kernel to make the label a PodGroup carries for
	// each kernel of its session.
	LabelKernelPrefix = "backend.ai/kernel-"
	AnnotationHash    = "backend.ai/spec-hash"
	// AnnotationPrepared is the JSON of the objects an environ Secret stands for.
	AnnotationPrepared = "backend.ai/prepared"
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
	containerName   = "kernel"
)

// The codes of a rejection.
const (
	CodeInvalid       = "invalid"
	CodeForbidden     = "forbidden"
	CodeSpecConflict  = "spec_conflict"
	CodeBadMount      = "bad_mount"
	CodeBadResource   = "bad_resource"
	CodeNoPodGroupAPI = "no_pod_group_api"
	CodeNotFound      = "not_found"
	CodeTooLarge      = "too_large"
)

const managedSelector = LabelManaged + "=true"
