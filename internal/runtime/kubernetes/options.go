package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

// TokenSource gives the bearer token of the ServiceAccount of the cluster. It is called on every
// request, so a source that rotates an expiring token returns the current one.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// AgentDirectory maps the agents of the scheduler to the nodes of the cluster. The agent of a
// node is named `<environment name>_<node name>`; its id is the one the agent row has.
type AgentDirectory interface {
	// NodeName returns the node of the agent, false for an agent that is not a node of the cluster.
	NodeName(ctx context.Context, id entity.AgentID) (string, bool, error)
	// AgentID returns the agent of the node, false for a node that no agent row has.
	AgentID(ctx context.Context, node string) (entity.AgentID, bool, error)
}

// RegistryCredentials gives the credential a Pod pulls the image of a registry with.
type RegistryCredentials interface {
	// Login returns the access values of the registry, false for a registry that needs no
	// credential.
	Login(ctx context.Context, id entity.ContainerRegistryID) (containerregistry.Login, bool, error)
}

// Options tunes the runtime. A zero field has the default in its comment.
type Options struct {
	// Client is the kube API client. When it is nil, Address, CAData and Token build one.
	Client kubernetes.Interface
	// MetadataClient lists and watches the Secrets as metadata only. When it is nil, Address,
	// CAData and Token build one; a Client given without a MetadataClient is an error.
	MetadataClient metadata.Interface
	// DynamicClient writes the Envoy Gateway objects. When Client is nil, Address, CAData and
	// Token build one; with a Client and no DynamicClient the gateway requests fail.
	DynamicClient dynamic.Interface
	// Address is the URL of kube-apiserver.
	Address string
	// CAData is the PEM of the certificate authority of kube-apiserver. Empty uses the system roots.
	CAData []byte
	// Token gives the bearer token of the requests.
	Token TokenSource

	// Namespace is the kernel namespace. Default "backend-ai".
	Namespace string
	// EnvironmentName is the name of the cluster in the names of its agents. Default "kubernetes".
	EnvironmentName string
	// ResourceGroup is the resource group the agents of the nodes first register in. Default "default".
	ResourceGroup string
	// VolumePVCPrefix is put before the id of a volume in the name of its PVC. Default "bai-volume-".
	VolumePVCPrefix string
	// DataGID is the group of the files of the vfolders when the kernel request has none. Zero is none.
	DataGID int32
	// ClusterDomain is the DNS domain of the cluster, which the search list of a kernel Pod that
	// joins a network ends with. Default "cluster.local".
	ClusterDomain string
	// KernelServiceAccount is the ServiceAccount of a kernel Pod. Empty is the default one of the namespace.
	KernelServiceAccount string

	// NodePoolLabel and NodePoolValue are the label of the nodes of the dedicated pool, which a
	// kernel Pod whose request has no NodeLabelKey selects. Default "backend.ai/node-pool" and
	// "kernel".
	NodePoolLabel string
	NodePoolValue string
	// NodeLabelKey is the label key of the cluster: Nodes reports the nodes that have it, with the
	// value. A kernel Pod is placed by the key of its request, not by this one.
	// Default NodePoolLabel.
	NodeLabelKey string
	// NodePoolToleration is the toleration of the taint of the pool. Default the taint
	// NodePoolLabel=NodePoolValue:NoSchedule. A kernel Pod with NodeLabelValues tolerates
	// the key of its request with each value, and also this toleration when it was given.
	NodePoolToleration *corev1.Toleration
	// ownToleration is set when NodePoolToleration was given.
	ownToleration bool

	// DeviceClasses maps an accelerator slot name to the DeviceClass of its ResourceClaim. Only
	// GPUSlot may be a key: a slot of a device count would be read as memory. The request name
	// of a claim is the slot name with its `.` and `_` made `-`, and must be a DNS label.
	// Default {GPUSlot: GPUDeviceClass}.
	DeviceClasses map[string]string
	// GPUSlot is the slot whose capacity Nodes reports from the ResourceSlices of GPUDriver: the
	// sum of the memory of its devices, in bytes. Default "cuda.mem".
	GPUSlot string
	// GPUMemoryCapacity is the name of the capacity of a device that holds its memory, a name
	// without a domain (the domain is GPUDriver) or `domain/name`, which a
	// request of a memory share consumes. A whole-device claim requests the whole capacity, and a
	// request policy of the driver rounds it up to its step, so the capacity must be a multiple of
	// the step. Default "memory".
	GPUMemoryCapacity string
	// GPUModelAttribute, GPUGenerationAttribute and GPUUUIDAttribute are the names of the
	// attributes of a device that hold its model name, generation and UUID, a name of GPUDriver
	// or `domain/name`. Default "productName", "architecture" and "uuid".
	GPUModelAttribute      string
	GPUGenerationAttribute string
	GPUUUIDAttribute       string
	// GPUDeviceAttributes are the string attributes a device of GPUDriver has to have to be a GPU,
	// to filter the devices as the selectors of the DeviceClass do: a MIG or partition device the
	// driver publishes next to the GPUs is no GPU. The node report counts only such devices and the
	// claims select only them. A name without a domain is an attribute of the driver. Default
	// none: every device with the memory capacity counts.
	GPUDeviceAttributes map[string]string
	// GPUDeviceClass is the DeviceClass of the GPUSlot in the default DeviceClasses. Default "gpu.nvidia.com".
	GPUDeviceClass string
	// GPUDriver is the DRA driver whose ResourceSlices give the GPUSlot capacity of a node. It
	// must be the driver of the devices the DeviceClass of the GPUSlot selects, which its claims
	// are limited to. Default "gpu.nvidia.com".
	GPUDriver string
	// AffinityWeight is the weight of the preferred node of the agent, 1 to 100. Default 100.
	AffinityWeight int32
	// EntrypointResources are the requests and limits of the initContainer that copies the
	// entrypoint. Default 50m CPU and 32Mi memory.
	EntrypointResources *corev1.ResourceRequirements

	// EntrypointImage is the image whose initContainer copies the kernel entrypoint to
	// EntrypointDir. Empty starts the image's own command and sets no probe of the entrypoint; the
	// health check of a request still sets its readiness probe.
	EntrypointImage string
	// EntrypointDir is where the entrypoint is mounted. Default "/opt/backend.ai/entrypoint".
	EntrypointDir string
	// BootstrapDir is where the bootstrap script of the kernel is mounted as bootstrap.sh. Default "/etc/backend.ai/bootstrap".
	BootstrapDir string
	// ReadinessPort is the port the probe of the kernel entrypoint opens: the readiness probe, or the
	// startup probe of a kernel with a health check. Default 2000.
	ReadinessPort int32

	// DiscoveryRetry is how long the watch routine waits before it asks the cluster again which
	// APIs it serves, after an answer that is not "not found". Default 5 seconds.
	DiscoveryRetry time.Duration
	// DisablePodGroups is for a cluster without the PodGroup API: it accepts only single-kernel sessions.
	DisablePodGroups bool
	// DisableNetworkIsolation is for a cluster whose CNI does not enforce NetworkPolicy: the runtime
	// makes no NetworkPolicy and deletes the ones it made. By default the kernel Pods are isolated.
	DisableNetworkIsolation bool
	// GatewayNamespace is the namespace of the Pods of Envoy Gateway, which may connect to the
	// kernel Pods. Default "envoy-gateway-system".
	GatewayNamespace string
	// CollectorNamespace and CollectorPodLabels select the Pods of the metrics Collector, which may
	// connect to the kernel and replica Pods. Default "bai-logs" and `app: otel-collector`.
	CollectorNamespace string
	CollectorPodLabels map[string]string
	// ConcurrencyLimit is the most kube API write requests in flight. Default 8.
	ConcurrencyLimit int
	// ExecConcurrency is the most execs of app commands at a time, apart from ConcurrencyLimit.
	// Default 8.
	ExecConcurrency int
	// ExecTimeout is how long one app command may take, longer than the 30 seconds the kernel
	// entrypoint waits for the port of an app. Default 150 seconds.
	ExecTimeout time.Duration
	// ExecOutputLimit is the most bytes read of each output of an app command. Default 64 KiB.
	ExecOutputLimit int
	// AppReasonLimit is the most bytes of the reason of a failed app command. Default 1024.
	AppReasonLimit int
	// ResyncPeriod is the resync period of the informers. Zero is no periodic resync; a list
	// resynchronizes the cache when the watch routine starts.
	ResyncPeriod time.Duration
	// PullSecretSyncPeriod is how often the maintenance routine deletes the pull Secrets of the
	// registries that have no credential any more and updates the ones whose credential changed,
	// and makes the base NetworkPolicies of the namespace (or deletes the policies of the runtime
	// when the network isolation is off).
	// Default 1 minute.
	PullSecretSyncPeriod time.Duration
	// Directory maps agents to nodes. Nil places no preference and reports no agent of a kernel.
	Directory AgentDirectory
	// Registries gives registry credentials. Nil creates no pull Secret.
	Registries RegistryCredentials
	// Now is the clock. Default time.Now.
	Now func() time.Time
}

// maxAffinityWeight is the largest weight of a preferred scheduling term.
const maxAffinityWeight = 100

// defaultDiscoveryRetry is the default of Options.DiscoveryRetry.
const defaultDiscoveryRetry = 5 * time.Second

// The defaults of Options.ExecConcurrency, ExecTimeout, ExecOutputLimit and AppReasonLimit.
const (
	defaultExecConcurrency = 8
	defaultExecTimeout     = 150 * time.Second
	defaultExecOutputLimit = 64 * 1024
	defaultAppReasonLimit  = 1024
)

// defaultPullSecretSyncPeriod is the default of Options.PullSecretSyncPeriod.
const defaultPullSecretSyncPeriod = time.Minute

func (o Options) withDefaults() (Options, error) {
	if o.Client == nil && o.Address == "" {
		return o, errors.New("kubernetes runtime: no client and no address")
	}
	if o.Client != nil && o.MetadataClient == nil {
		return o, errors.New("kubernetes runtime: a client without a metadata client")
	}
	o.Namespace = orDefault(o.Namespace, "backend-ai")
	o.EnvironmentName = orDefault(o.EnvironmentName, "kubernetes")
	o.ResourceGroup = orDefault(o.ResourceGroup, "default")
	o.VolumePVCPrefix = orDefault(o.VolumePVCPrefix, "bai-volume-")
	o.ClusterDomain = orDefault(o.ClusterDomain, "cluster.local")
	o.GatewayNamespace = orDefault(o.GatewayNamespace, "envoy-gateway-system")
	o.CollectorNamespace = orDefault(o.CollectorNamespace, "bai-logs")
	if len(o.CollectorPodLabels) == 0 {
		o.CollectorPodLabels = map[string]string{"app": "otel-collector"}
	}
	o.NodePoolLabel = orDefault(o.NodePoolLabel, executionenvironment.DefaultNodeLabelKey)
	o.NodePoolValue = orDefault(o.NodePoolValue, executionenvironment.DefaultNodeLabelValue)
	o.NodeLabelKey = orDefault(o.NodeLabelKey, o.NodePoolLabel)
	o.GPUDriver = orDefault(o.GPUDriver, "gpu.nvidia.com")
	o.EntrypointDir = orDefault(o.EntrypointDir, "/opt/backend.ai/entrypoint")
	o.ownToleration = o.NodePoolToleration != nil
	if !o.ownToleration {
		o.NodePoolToleration = &corev1.Toleration{
			Key: o.NodePoolLabel, Operator: corev1.TolerationOpEqual, Value: o.NodePoolValue, Effect: corev1.TaintEffectNoSchedule,
		}
	}
	o.GPUSlot = orDefault(o.GPUSlot, "cuda.mem")
	o.GPUMemoryCapacity = orDefault(o.GPUMemoryCapacity, "memory")
	o.GPUDeviceClass = orDefault(o.GPUDeviceClass, "gpu.nvidia.com")
	o.GPUModelAttribute = orDefault(o.GPUModelAttribute, "productName")
	o.GPUGenerationAttribute = orDefault(o.GPUGenerationAttribute, "architecture")
	o.GPUUUIDAttribute = orDefault(o.GPUUUIDAttribute, "uuid")
	if o.DeviceClasses == nil {
		o.DeviceClasses = map[string]string{o.GPUSlot: o.GPUDeviceClass}
	}
	if err := o.validateDeviceNames(); err != nil {
		return o, err
	}
	if err := o.validateDeviceClasses(); err != nil {
		return o, err
	}
	if err := o.validateNames(); err != nil {
		return o, err
	}
	if o.AffinityWeight == 0 {
		o.AffinityWeight = maxAffinityWeight
	}
	if o.AffinityWeight < 1 || o.AffinityWeight > maxAffinityWeight {
		return o, fmt.Errorf("kubernetes runtime: the affinity weight %d is not between 1 and %d", o.AffinityWeight, maxAffinityWeight)
	}
	if o.DiscoveryRetry <= 0 {
		o.DiscoveryRetry = defaultDiscoveryRetry
	}
	if o.PullSecretSyncPeriod <= 0 {
		o.PullSecretSyncPeriod = defaultPullSecretSyncPeriod
	}
	if o.EntrypointResources == nil {
		l := make(corev1.ResourceList)
		l[corev1.ResourceCPU] = resource.MustParse("50m")
		l[corev1.ResourceMemory] = resource.MustParse("32Mi")
		o.EntrypointResources = &corev1.ResourceRequirements{Requests: l, Limits: l.DeepCopy()}
	}
	o.BootstrapDir = orDefault(o.BootstrapDir, "/etc/backend.ai/bootstrap")
	if o.ReadinessPort == 0 {
		o.ReadinessPort = 2000
	}
	if o.ConcurrencyLimit <= 0 {
		o.ConcurrencyLimit = 8
	}
	if o.ExecConcurrency <= 0 {
		o.ExecConcurrency = defaultExecConcurrency
	}
	if o.ExecTimeout <= 0 {
		o.ExecTimeout = defaultExecTimeout
	}
	if o.ExecOutputLimit <= 0 {
		o.ExecOutputLimit = defaultExecOutputLimit
	}
	if o.AppReasonLimit <= 0 {
		o.AppReasonLimit = defaultAppReasonLimit
	}
	o.ResyncPeriod = max(o.ResyncPeriod, 0)
	if o.Now == nil {
		o.Now = time.Now
	}
	return o, nil
}

// qualify splits a qualified name into its domain and its name; a name without a domain belongs
// to the GPU driver.
func (o Options) qualify(name string) (domain, short string) {
	if d, n, ok := strings.Cut(name, "/"); ok {
		return d, n
	}
	return o.GPUDriver, name
}

// validateDeviceNames checks that the capacity and the attributes of devices are named well: a
// name (a C identifier of at most DeviceMaxIDLength characters) or `domain/name` with a DNS
// subdomain of at most DeviceMaxDomainLength characters, and the attribute values of the length the
// kube API takes.
func (o Options) validateDeviceNames() error {
	names := []string{o.GPUMemoryCapacity, o.GPUModelAttribute, o.GPUGenerationAttribute, o.GPUUUIDAttribute}
	for n := range o.GPUDeviceAttributes {
		names = append(names, n)
	}
	for _, n := range names {
		d, short := o.qualify(n)
		if errs := validation.IsDNS1123Subdomain(d); len(errs) > 0 || len(d) > resourcev1.DeviceMaxDomainLength || !isIdentifier(short) {
			return fmt.Errorf("kubernetes runtime: the device name %q is not a name or domain/name of a C identifier (%d characters at most) and a DNS subdomain (%d characters at most)", n, resourcev1.DeviceMaxIDLength, resourcev1.DeviceMaxDomainLength)
		}
	}
	for n, v := range o.GPUDeviceAttributes {
		if len(v) > resourcev1.DeviceAttributeMaxValueLength {
			return fmt.Errorf("kubernetes runtime: the value of the device attribute %q is over %d characters", n, resourcev1.DeviceAttributeMaxValueLength)
		}
	}
	return nil
}

// validateNames checks the names the kube API takes as DNS subdomains: the GPU driver, the
// DeviceClasses, the ServiceAccount, the cluster domain and a PVC name made of the prefix.
func (o Options) validateNames() error {
	type field struct{ name, value string }
	fields := []field{{"GPUDriver", o.GPUDriver}, {"ClusterDomain", o.ClusterDomain}, {"GatewayNamespace", o.GatewayNamespace}, {"CollectorNamespace", o.CollectorNamespace}, {"VolumePVCPrefix", o.VolumePVCPrefix + strings.Repeat("0", 36)}}
	if o.KernelServiceAccount != "" {
		fields = append(fields, field{"KernelServiceAccount", o.KernelServiceAccount})
	}
	for _, class := range o.DeviceClasses {
		fields = append(fields, field{"DeviceClasses", class})
	}
	if len(o.GPUDriver) > resourcev1.DriverNameMaxLength {
		return fmt.Errorf("kubernetes runtime: GPUDriver %q is over %d characters", o.GPUDriver, resourcev1.DriverNameMaxLength)
	}
	for _, f := range fields {
		if errs := validation.IsDNS1123Subdomain(f.value); len(errs) > 0 {
			return fmt.Errorf("kubernetes runtime: %s %q is not a DNS subdomain: %s", f.name, f.value, errs[0])
		}
	}
	return nil
}

// isIdentifier reports whether v is a C identifier of at most DeviceMaxIDLength characters.
func isIdentifier(v string) bool {
	if len(v) < 1 || len(v) > resourcev1.DeviceMaxIDLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// validateDeviceClasses checks the slots of DeviceClasses and the names of their requests.
func (o Options) validateDeviceClasses() error {
	names := make(map[string]string, len(o.DeviceClasses))
	for slot, class := range o.DeviceClasses {
		if slot != o.GPUSlot {
			return fmt.Errorf("kubernetes runtime: the slot %q of DeviceClasses is not the GPU slot %q", slot, o.GPUSlot)
		}
		if class == "" {
			return fmt.Errorf("kubernetes runtime: the DeviceClass of the slot %q is empty", slot)
		}
		name := sanitize(slot)
		if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
			return fmt.Errorf("kubernetes runtime: the request name %q of the slot %q is not a DNS label: %s", name, slot, errs[0])
		}
		if other, ok := names[name]; ok {
			return fmt.Errorf("kubernetes runtime: the slots %q and %q have the request name %q", other, slot, name)
		}
		names[name] = slot
	}
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
