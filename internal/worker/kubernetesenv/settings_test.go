package kubernetesenv

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

type node struct{}

func (node) NodeName(context.Context, entity.ExecutionEnvironmentID, entity.AgentID) (string, bool, error) {
	return "node-a", true, nil
}

func (node) AgentID(context.Context, entity.ExecutionEnvironmentID, string) (entity.AgentID, bool, error) {
	return entity.AgentID{}, false, nil
}

func ptr[T any](v T) *T { return &v }

func baseRegistration() executionenvironment.Registration {
	return executionenvironment.Registration{
		ExecutionEnvironment: executionenvironment.ExecutionEnvironment{
			ID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())), Name: "cluster-a", Kind: executionenvironment.KindKubernetes,
			APIAddress: ptr("https://kube.example.com"), Namespace: ptr("bai"),
		},
		Credential: &executionenvironment.CredentialMaterial{Kind: executionenvironment.CredentialKindToken, Secret: []byte(`{"token":"t0ken"}`)},
	}
}

// runtimeOf builds the runtime of the registration on a fake clientset, with the options the
// factory makes.
func runtimeOf(t *testing.T, reg executionenvironment.Registration) (*kubernetes.Runtime, *k8sfake.Clientset) {
	t.Helper()
	o, err := Factory{Agents: node{}}.options(reg)
	if err != nil {
		t.Fatal(err)
	}
	client := k8sfake.NewClientset()
	client.Resources = []*metav1.APIResourceList{{
		GroupVersion: "scheduling.k8s.io/v1beta1", APIResources: []metav1.APIResource{{Name: "podgroups"}},
	}}
	o.Client = client
	o.MetadataClient = metadatafake.NewSimpleMetadataClient(runtime.NewScheme())
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return rt, client
}

func kernel(opts ...func(*session.KernelRequest)) session.KernelRequest {
	req := session.KernelRequest{
		Kernel: entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7())), SessionID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())),
		AgentID: entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), Image: "cr.example/python:3.13", Architecture: "x86_64",
		Resources:   []session.Slot{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "1073741824"}},
		ClusterSize: 1, ClusterRole: "main", ClusterHostname: "main1",
	}
	req.Name = req.Kernel.String()
	for _, o := range opts {
		o(&req)
	}
	return req
}

func start(t *testing.T, rt *kubernetes.Runtime, req session.KernelRequest) {
	t.Helper()
	if reply, err := rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	if reply, err := rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel = %+v, %v", reply, err)
	}
}

func gpu(r *session.KernelRequest) {
	r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
}

func TestTheGPUDriverOfTheEnvironmentIsTheDriverOfTheClaim(t *testing.T) {
	reg := baseRegistration()
	reg.GPUDriver = ptr("gpu.example.com")
	reg.GPUDeviceClass = ptr("gpu.example.com")
	rt, client := runtimeOf(t, reg)
	req := kernel(gpu)
	start(t, rt, req)
	claim, err := client.ResourceV1().ResourceClaims("bai").Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil || len(claim.Spec.Devices.Requests) != 1 {
		t.Fatalf("claim = %+v, %v, want one request", claim, err)
	}
	exact := claim.Spec.Devices.Requests[0].Exactly
	if exact.DeviceClassName != "gpu.example.com" || !strings.Contains(exact.Selectors[0].CEL.Expression, `device.driver == "gpu.example.com"`) {
		t.Fatalf("request = %+v, want the DeviceClass and the driver gpu.example.com", exact)
	}
}

func TestAnEnvironmentWithNoSettingsKeepsTheDefaults(t *testing.T) {
	rt, client := runtimeOf(t, baseRegistration())
	req := kernel(gpu)
	start(t, rt, req)
	claim, err := client.ResourceV1().ResourceClaims("bai").Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	exact := claim.Spec.Devices.Requests[0].Exactly
	if exact.DeviceClassName != "gpu.nvidia.com" || !strings.Contains(exact.Selectors[0].CEL.Expression, `device.driver == "gpu.nvidia.com"`) {
		t.Fatalf("request = %+v, want the default DeviceClass and driver", exact)
	}
	pod, err := client.CoreV1().Pods("bai").Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil || len(pod.Spec.InitContainers) != 0 || pod.Spec.Containers[0].ReadinessProbe != nil || pod.Spec.ServiceAccountName != "" {
		t.Fatalf("pod = %+v, %v, want no entrypoint initContainer, no probe and no ServiceAccount", pod.Spec, err)
	}
}

func TestTheEntrypointImageAddsTheInitContainerAndTheReadinessProbe(t *testing.T) {
	reg := baseRegistration()
	reg.EntrypointImage = ptr("cr.example/entrypoint:1")
	reg.KernelServiceAccount = ptr("kernel")
	rt, client := runtimeOf(t, reg)
	req := kernel()
	start(t, rt, req)
	pod, err := client.CoreV1().Pods("bai").Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pod.Spec.InitContainers) != 1 || pod.Spec.InitContainers[0].Image != "cr.example/entrypoint:1" {
		t.Errorf("init containers = %+v, want the entrypoint image", pod.Spec.InitContainers)
	}
	if pod.Spec.Containers[0].ReadinessProbe == nil {
		t.Error("the kernel container has no readiness probe")
	}
	if pod.Spec.ServiceAccountName != "kernel" {
		t.Errorf("service account = %q, want kernel", pod.Spec.ServiceAccountName)
	}
}

func TestDisablePodGroupsRunsASingleKernelSessionWithoutAPodGroup(t *testing.T) {
	reg := baseRegistration()
	reg.DisablePodGroups = true
	rt, client := runtimeOf(t, reg)
	req := kernel()
	start(t, rt, req)
	if groups, err := client.SchedulingV1beta1().PodGroups("bai").List(t.Context(), metav1.ListOptions{}); err != nil || len(groups.Items) != 0 {
		t.Fatalf("pod groups = %+v, %v, want none", groups, err)
	}
	multi := kernel(func(r *session.KernelRequest) { r.ClusterSize = 2 })
	if reply, err := rt.Kernels().PrepareKernel(t.Context(), multi); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNoPodGroupAPI {
		t.Fatalf("multi kernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeNoPodGroupAPI)
	}
}

func TestTheOptionsFollowTheRegistration(t *testing.T) {
	reg := baseRegistration()
	reg.GPUMemoryCapacity = ptr("example.com/mem")
	reg.GPUModelAttribute, reg.GPUGenerationAttribute, reg.GPUUUIDAttribute = ptr("model"), ptr("generation"), ptr("id")
	reg.GPUDeviceAttributes = map[string]string{"type": "gpu"}
	reg.GPUDeviceClass = ptr("gpu-class")
	reg.VolumePVCPrefix = ptr("vol-")
	reg.ClusterDomain = ptr("k8s.example.com")
	o, err := Factory{Agents: node{}}.options(reg)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case o.GPUMemoryCapacity != "example.com/mem", o.GPUDeviceAttributes["type"] != "gpu",
		o.GPUModelAttribute != "model", o.GPUGenerationAttribute != "generation", o.GPUUUIDAttribute != "id",
		o.GPUDeviceClass != "gpu-class", o.VolumePVCPrefix != "vol-", o.ClusterDomain != "k8s.example.com":
		t.Fatalf("options = %+v, want the values of the registration", o)
	}
}

// TestTheDomainAndTheRuntimeAgreeOnTheValues puts each value through the check of the API and
// through kubernetes.New: a value the API accepts has to build a runtime, and a value the API
// rejects has to be one the runtime rejects too. The rules only the domain applies (the length
// of the strings the schemas limit, the number of entries, the non-empty text) are not in the table.
func TestTheDomainAndTheRuntimeAgreeOnTheValues(t *testing.T) {
	long := func(n int) *string { return ptr(strings.Repeat("a", n)) }
	label63 := strings.Repeat("a", 63)
	for _, c := range []struct {
		name   string
		mutate func(*executionenvironment.Settings)
		valid  bool
	}{
		{"no setting", func(*executionenvironment.Settings) {}, true},
		{"every setting", func(s *executionenvironment.Settings) {
			s.GPUDriver, s.GPUDeviceClass, s.GPUMemoryCapacity = ptr("gpu.example.com"), ptr("gpu.example.com"), ptr("example.com/memory")
			s.GPUDeviceAttributes = map[string]string{"type": "gpu", "example.com/model": "a100"}
			s.EntrypointImage, s.KernelServiceAccount = ptr("cr.example/entrypoint:1"), ptr("kernel")
			s.VolumePVCPrefix, s.ClusterDomain, s.DisablePodGroups = ptr("vol-"), ptr("cluster.example.com"), true
		}, true},
		{"a driver of 63 characters", func(s *executionenvironment.Settings) { s.GPUDriver = long(63) }, true},
		{"a driver of 64 characters", func(s *executionenvironment.Settings) { s.GPUDriver = long(64) }, false},
		{"a DeviceClass of 253 characters", func(s *executionenvironment.Settings) {
			s.GPUDeviceClass = ptr(strings.Join([]string{label63, label63, label63, strings.Repeat("a", 61)}, "."))
		}, true},
		{"a DeviceClass of 254 characters", func(s *executionenvironment.Settings) {
			s.GPUDeviceClass = ptr(strings.Join([]string{label63, label63, label63, strings.Repeat("a", 62)}, "."))
		}, false},
		{"a capacity domain of 63 characters", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr(label63 + "/memory") }, true},
		{"a capacity domain of 64 characters", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr(strings.Repeat("a", 64) + "/memory") }, false},
		{"the attribute names", func(s *executionenvironment.Settings) {
			s.GPUModelAttribute, s.GPUGenerationAttribute, s.GPUUUIDAttribute = ptr("model"), ptr("example.com/generation"), ptr("uuid")
		}, true},
		{"a model attribute with a hyphen", func(s *executionenvironment.Settings) { s.GPUModelAttribute = ptr("product-name") }, false},
		{"a generation attribute with an empty domain", func(s *executionenvironment.Settings) { s.GPUGenerationAttribute = ptr("/architecture") }, false},
		{"a UUID attribute of 33 characters", func(s *executionenvironment.Settings) { s.GPUUUIDAttribute = long(33) }, false},
		{"an attribute value of 64 characters", func(s *executionenvironment.Settings) { s.GPUDeviceAttributes = map[string]string{"type": *long(64)} }, true},
		{"an attribute value of 65 characters", func(s *executionenvironment.Settings) { s.GPUDeviceAttributes = map[string]string{"type": *long(65)} }, false},
		{"an upper case driver", func(s *executionenvironment.Settings) { s.GPUDriver = ptr("GPU.example.com") }, false},
		{"a driver with an empty label", func(s *executionenvironment.Settings) { s.GPUDriver = ptr("gpu..com") }, false},
		{"a DeviceClass with a slash", func(s *executionenvironment.Settings) { s.GPUDeviceClass = ptr("a/b") }, false},
		{"a DeviceClass with an underscore", func(s *executionenvironment.Settings) { s.GPUDeviceClass = ptr("a_b") }, false},
		{"a capacity name of 32 characters", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("_" + strings.Repeat("A", 31)) }, true},
		{"a capacity name of 33 characters", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = long(33) }, false},
		{"a capacity name with a hyphen", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("my-memory") }, false},
		{"a capacity name that starts with a digit", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("1memory") }, false},
		{"a capacity name with two slashes", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("a.com/b/c") }, false},
		{"a capacity domain of upper case", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("Example.com/memory") }, false},
		{"an attribute name with an empty domain", func(s *executionenvironment.Settings) { s.GPUDeviceAttributes = map[string]string{"/type": "gpu"} }, false},
		{"an attribute name with a hyphen", func(s *executionenvironment.Settings) { s.GPUDeviceAttributes = map[string]string{"gpu-type": "a"} }, false},
		{"a ServiceAccount of upper case", func(s *executionenvironment.Settings) { s.KernelServiceAccount = ptr("Kernel") }, false},
		{"a ServiceAccount with a dot", func(s *executionenvironment.Settings) { s.KernelServiceAccount = ptr("kernel.sa") }, true},
		{"a PVC prefix with a dot", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = ptr("bai.vol-") }, true},
		{"a PVC prefix that makes an empty label", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = ptr("vol..") }, false},
		{"a PVC prefix of 217 characters", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = long(217) }, true},
		{"a PVC prefix of 218 characters", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = long(218) }, false},
		{"a PVC prefix of upper case", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = ptr("Vol") }, false},
		{"a cluster domain with an underscore", func(s *executionenvironment.Settings) { s.ClusterDomain = ptr("a_b.local") }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg := baseRegistration()
			c.mutate(&reg.Settings)
			in := executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake, Settings: reg.Settings}
			apiErr := in.Validate()
			o, err := Factory{Agents: node{}}.options(reg)
			if err != nil {
				t.Fatal(err)
			}
			o.Client, o.MetadataClient = k8sfake.NewClientset(), metadatafake.NewSimpleMetadataClient(runtime.NewScheme())
			_, runtimeErr := kubernetes.New(t.Context(), o)
			if c.valid && (apiErr != nil || runtimeErr != nil) {
				t.Fatalf("the value is valid: the api says %v, the runtime says %v", apiErr, runtimeErr)
			}
			if !c.valid && (apiErr == nil || runtimeErr == nil) {
				t.Fatalf("the value is invalid: the api says %v, the runtime says %v", apiErr, runtimeErr)
			}
		})
	}
}

func policyNames(t *testing.T, client *k8sfake.Clientset) []string {
	t.Helper()
	list, err := client.NetworkingV1().NetworkPolicies("bai").List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range list.Items {
		names = append(names, p.Name)
	}
	return names
}

func TestNetworkIsolationOffMakesNoNetworkPolicy(t *testing.T) {
	reg := baseRegistration()
	reg.NetworkIsolation = false
	rt, client := runtimeOf(t, reg)
	start(t, rt, kernel())
	if got := policyNames(t, client); len(got) != 0 {
		t.Fatalf("policies = %v, want none with the isolation off", got)
	}
}

func TestNetworkIsolationOnMakesTheBasePoliciesWithTheGatewayNamespace(t *testing.T) {
	reg := baseRegistration()
	reg.NetworkIsolation = true
	reg.GatewayNamespace = ptr("gateways")
	rt, client := runtimeOf(t, reg)
	start(t, rt, kernel())
	got := policyNames(t, client)
	slices.Sort(got)
	if want := []string{"bai-collector", "bai-kernel-deny", "bai-kernel-gateway", "bai-replica-gateway"}; !slices.Equal(got, want) {
		t.Fatalf("policies = %v, want %v", got, want)
	}
	for _, name := range []string{"bai-kernel-gateway", "bai-replica-gateway"} {
		p, err := client.NetworkingV1().NetworkPolicies("bai").Get(t.Context(), name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if ns := p.Spec.Ingress[0].From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"]; ns != "gateways" {
			t.Errorf("gateway namespace of %s = %q, want gateways", name, ns)
		}
	}
}

func TestTheNodePoolLabelIsTheNodeLabelKey(t *testing.T) {
	reg := baseRegistration()
	reg.NodeLabelKey = ptr("pool")
	o, err := Factory{Agents: node{}}.options(reg)
	if err != nil {
		t.Fatal(err)
	}
	if o.NodePoolLabel != "pool" || o.NodePoolValue != "" || o.NodeLabelKey != "" {
		t.Errorf("options = %q=%q, key %q, want the key and the defaults of the runtime", o.NodePoolLabel, o.NodePoolValue, o.NodeLabelKey)
	}
}
