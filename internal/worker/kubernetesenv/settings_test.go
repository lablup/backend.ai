package kubernetesenv

import (
	"context"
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
		ResourceGroupName: "gpu-pool",
		Credential:        &executionenvironment.CredentialMaterial{Kind: executionenvironment.CredentialKindToken, Secret: []byte(`{"token":"t0ken"}`)},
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
	reg.GPUDeviceAttributes = map[string]string{"type": "gpu"}
	reg.GPUDeviceClasses = map[string]string{"cuda.mem": "gpu-class"}
	reg.VolumePVCPrefix = ptr("vol-")
	reg.ClusterDomain = ptr("k8s.example.com")
	o, err := Factory{Agents: node{}}.options(reg)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case o.ResourceGroup != "gpu-pool", o.GPUMemoryCapacity != "example.com/mem", o.GPUDeviceAttributes["type"] != "gpu",
		o.DeviceClasses["cuda.mem"] != "gpu-class", o.VolumePVCPrefix != "vol-", o.ClusterDomain != "k8s.example.com":
		t.Fatalf("options = %+v, want the values of the registration", o)
	}
	if _, err := kubernetes.New(t.Context(), withClients(o)); err != nil {
		t.Fatalf("the runtime refuses the options of a valid registration: %v", err)
	}
}

func withClients(o kubernetes.Options) kubernetes.Options {
	o.Client = k8sfake.NewClientset()
	o.MetadataClient = metadatafake.NewSimpleMetadataClient(runtime.NewScheme())
	return o
}
