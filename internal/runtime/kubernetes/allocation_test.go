package kubernetes_test

import (
	"reflect"
	"testing"

	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// The report names the GPUs the claim of the kernel got: the memory of a share only, the devices
// of another driver not at all, and nothing before the allocation.
func TestTheReportNamesTheGPUsOfTheClaim(t *testing.T) {
	const kernel = "01990000-0000-7000-8000-000000000001"
	whole := func(driver, device string) resourcev1.DeviceRequestAllocationResult {
		return resourcev1.DeviceRequestAllocationResult{Driver: driver, Pool: "node-a", Device: device}
	}
	share := func(capacity resourcev1.QualifiedName) resourcev1.DeviceRequestAllocationResult {
		r := whole("gpu.nvidia.com", "gpu-0")
		r.ConsumedCapacity = map[resourcev1.QualifiedName]resource.Quantity{capacity: resource.MustParse("4Gi")}
		return r
	}
	shared := int64(4) << 30
	got := func(memory *int64, devices ...string) *session.KernelAllocation {
		out := &session.KernelAllocation{}
		for _, d := range devices {
			out.Devices = append(out.Devices, session.AllocatedDevice{Driver: "gpu.nvidia.com", Pool: "node-a", Name: d, SharedMemory: memory})
		}
		return out
	}
	for name, tc := range map[string]struct {
		results []resourcev1.DeviceRequestAllocationResult
		want    *session.KernelAllocation
	}{
		"two whole devices": {
			results: []resourcev1.DeviceRequestAllocationResult{whole("gpu.nvidia.com", "gpu-0"), whole("nic.example.com", "nic-0"), whole("gpu.nvidia.com", "gpu-1")},
			want:    got(nil, "gpu-0", "gpu-1"),
		},
		"a memory share":                  {results: []resourcev1.DeviceRequestAllocationResult{share("memory")}, want: got(&shared, "gpu-0")},
		"a share of a qualified capacity": {results: []resourcev1.DeviceRequestAllocationResult{share("gpu.nvidia.com/memory")}, want: got(&shared, "gpu-0")},
		"not allocated":                   {},
	} {
		t.Run(name, func(t *testing.T) {
			claim := &resourcev1.ResourceClaim{ObjectMeta: metav1.ObjectMeta{
				Name: "claim-" + kernel, Namespace: testNamespace, Labels: map[string]string{"backend.ai/managed": "true"},
			}}
			if tc.results != nil {
				claim.Status.Allocation = &resourcev1.AllocationResult{Devices: resourcev1.DeviceAllocationResult{Results: tc.results}}
			}
			e := newEnv(t, nil, claim)
			e.start(t)
			if rep := observeOne(t, e, kernel); !reflect.DeepEqual(rep.Allocation, tc.want) {
				t.Errorf("allocation = %+v, want %+v", rep.Allocation, tc.want)
			}
		})
	}
}

func TestAKernelWithNoClaimHasNoKnownAllocation(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	if rep := observeOne(t, e, "01990000-0000-7000-8000-000000000002"); rep.Allocation != nil {
		t.Errorf("allocation = %+v, want unknown", rep.Allocation)
	}
}
