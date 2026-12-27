package kubernetes_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/checker"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const (
	nvidia = "gpu.nvidia.com"
	gib80  = int64(80 << 30)
)

// gpu is a device a selector is evaluated on; an empty model is a device with no model name.
type gpu struct {
	model  string
	memory int64
}

// selects evaluates the selector on the device.
func selects(t *testing.T, selector string, d gpu) bool {
	t.Helper()
	attributes := map[string]any{}
	if d.model != "" {
		attributes[nvidia] = map[string]any{"productName": d.model}
	}
	return selectsAttributes(t, selector, attributes, d.memory)
}

// selectorEnv is CEL with the device of a selector. quantity and compareTo, which the cluster adds
// to CEL, are on integers here.
func selectorEnv(t *testing.T) *cel.Env {
	t.Helper()
	env, err := cel.NewEnv(
		cel.Variable("device", cel.MapType(cel.StringType, cel.DynType)),
		cel.Function("quantity", cel.Overload("quantity_string", []*cel.Type{cel.StringType}, cel.IntType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				s, _ := v.Value().(string)
				n, err := strconv.ParseInt(s, 10, 64)
				if err != nil {
					return types.WrapErr(err)
				}
				return types.Int(n)
			}))),
		cel.Function("compareTo", cel.MemberOverload("int_compare_to", []*cel.Type{cel.DynType, cel.IntType}, cel.IntType,
			cel.BinaryBinding(func(a, b ref.Val) ref.Val {
				x, _ := a.Value().(int64)
				y, _ := b.Value().(int64)
				return types.Int(min(max(x-y, -1), 1))
			}))),
	)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// deviceSizes bounds the parts of a device as the cluster does: the names and the values by their
// maximum length, the maps by the entries of a device. The path of a part is `device`, the field,
// then `@keys` or `@values` for each map index.
type deviceSizes struct{}

func (deviceSizes) EstimateSize(node checker.AstNode) *checker.SizeEstimate {
	path := node.Path()
	var size uint64
	switch {
	case len(path) == 2 && path[1] == "driver":
		size = resourcev1.DriverNameMaxLength
	case len(path) == 2:
		size = resourcev1.ResourceSliceMaxAttributesAndCapacitiesPerDevice
	case len(path) == 3 && path[2] == "@values":
		size = resourcev1.ResourceSliceMaxAttributesAndCapacitiesPerDevice
	case len(path) == 3:
		size = resourcev1.DeviceMaxDomainLength
	case len(path) == 4 && path[3] == "@values":
		size = resourcev1.DeviceAttributeMaxValueLength
	case len(path) == 4:
		size = resourcev1.DeviceMaxIDLength
	default:
		return nil
	}
	return &checker.SizeEstimate{Max: size}
}

func (deviceSizes) EstimateCallCost(string, string, *checker.AstNode, []checker.AstNode) *checker.CallEstimate {
	return nil
}

// estimateCost is the worst-case cost of the selector, which the cluster limits.
func estimateCost(t *testing.T, selector string) uint64 {
	t.Helper()
	env := selectorEnv(t)
	ast, issues := env.Compile(selector)
	if err := issues.Err(); err != nil {
		t.Fatalf("compile %q: %v", selector, err)
	}
	cost, err := env.EstimateCost(ast, deviceSizes{})
	if err != nil {
		t.Fatal(err)
	}
	return cost.Max
}

// selectsAttributes evaluates the selector on a device of the attributes and the memory.
func selectsAttributes(t *testing.T, selector string, attributes map[string]any, memory int64) bool {
	t.Helper()
	env := selectorEnv(t)
	ast, issues := env.Compile(selector)
	if err := issues.Err(); err != nil {
		t.Fatalf("compile %q: %v", selector, err)
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := program.Eval(map[string]any{"device": map[string]any{
		"driver": nvidia, "allowMultipleAllocations": true, "attributes": attributes,
		"capacity": map[string]any{nvidia: map[string]any{"memory": memory}},
	}})
	if err != nil {
		t.Fatalf("evaluate %q: %v", selector, err)
	}
	return out.Value() == true
}

// settled places the kernel on a model with the names, or, with no names argument, on a device
// with no model name.
func settled(memory int64, names ...session.DeviceModelName) kernelOpt {
	return func(r *session.KernelRequest) {
		r.Device = &session.KernelDevice{Memory: memory}
		if names != nil {
			r.Device.Model = &session.KernelDeviceModel{Names: names}
		}
	}
}

func named(driver, name string) session.DeviceModelName {
	return session.DeviceModelName{Driver: driver, Name: name}
}

// memoryShare asks for a share of 10 GiB of one device.
func memoryShare(r *session.KernelRequest) {
	r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "10737418240"})
}

// claimRequest prepares the kernel and returns the selector and the memory of its one request.
func claimRequest(t *testing.T, opts ...kernelOpt) (string, int64) {
	t.Helper()
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), opts...)
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	exact := claimOf(t, e, req).Spec.Devices.Requests[0].Exactly
	memory := exact.Capacity.Requests["memory"]
	return exact.Selectors[0].CEL.Expression, memory.Value()
}

func TestAClaimOfASettledModelSelectsItsNamesAndMemory(t *testing.T) {
	names := []session.DeviceModelName{named(nvidia, "NVIDIA H100"), named(nvidia, "H100 PCIe"), named("gpu.other.example", "Other H100")}
	for name, c := range map[string]struct {
		kernel []kernelOpt
		memory int64
	}{
		"whole devices": {[]kernelOpt{wholeDevices(40 << 30), settled(gib80, names...)}, gib80},
		"memory share":  {[]kernelOpt{memoryShare, settled(gib80, names...)}, 10 << 30},
	} {
		t.Run(name, func(t *testing.T) {
			selector, memory := claimRequest(t, c.kernel...)
			if memory != c.memory {
				t.Errorf("memory requested = %d, want %d", memory, c.memory)
			}
			if strings.Contains(selector, "Other H100") {
				t.Errorf("selector %q holds the name of another driver", selector)
			}
			for d, want := range map[gpu]bool{
				{"NVIDIA H100", gib80}: true, {"H100 PCIe", gib80}: true, {"NVIDIA H100", 40 << 30}: false,
				{"NVIDIA A100", gib80}: false, {"Other H100", gib80}: false, {"", gib80}: false,
			} {
				if got := selects(t, selector, d); got != want {
					t.Errorf("%+v selected = %t, want %t", d, got, want)
				}
			}
		})
	}
}

func TestAClaimOfASettledMemorySelectsDevicesWithNoModelName(t *testing.T) {
	for name, kernel := range map[string][]kernelOpt{
		"whole devices": {wholeDevices(40 << 30), settled(gib80)},
		"memory share":  {memoryShare, settled(gib80)},
	} {
		t.Run(name, func(t *testing.T) {
			selector, _ := claimRequest(t, kernel...)
			for d, want := range map[gpu]bool{{"", gib80}: true, {"", 40 << 30}: false, {"NVIDIA H100", gib80}: false} {
				if got := selects(t, selector, d); got != want {
					t.Errorf("%+v selected = %t, want %t", d, got, want)
				}
			}
		})
	}
}

// A device whose model name is empty or not a string has no model name.
func TestAClaimOfASettledMemorySelectsADeviceWhoseNameIsNoName(t *testing.T) {
	selector, _ := claimRequest(t, memoryShare, settled(gib80))
	for name, value := range map[string]any{"empty": "", "number": int64(1), "boolean": true, "list": []string{"H100"}} {
		attributes := map[string]any{nvidia: map[string]any{"productName": value}}
		if !selectsAttributes(t, selector, attributes, gib80) {
			t.Errorf("%s: selector %q does not select the device", name, selector)
		}
	}
}

// A cluster rejects a claim whose selector has an estimated cost over its limit.
func TestTheSelectorsAreUnderTheCostLimitOfTheCluster(t *testing.T) {
	// The names of a model that fill most of the length of a selector.
	many := make([]session.DeviceModelName, 140)
	for i := range many {
		many[i] = named(nvidia, strings.Repeat("x", 60)+strconv.Itoa(i))
	}
	attributes := func(o *kubernetes.Options) {
		o.GPUDeviceAttributes = map[string]string{"type": "gpu", "example.com/tier": "a"}
	}
	for name, c := range map[string]struct {
		options func(*kubernetes.Options)
		kernel  []kernelOpt
	}{
		"memory of whole devices":   {nil, []kernelOpt{wholeDevices(gib80)}},
		"named, whole devices":      {nil, []kernelOpt{wholeDevices(gib80), settled(gib80, named(nvidia, "H100"))}},
		"named, share":              {nil, []kernelOpt{memoryShare, settled(gib80, named(nvidia, "H100"))}},
		"many names":                {nil, []kernelOpt{memoryShare, settled(gib80, many...)}},
		"no name, whole devices":    {nil, []kernelOpt{wholeDevices(gib80), settled(gib80)}},
		"no name, share":            {nil, []kernelOpt{memoryShare, settled(gib80)}},
		"named, device attributes":  {attributes, []kernelOpt{memoryShare, settled(gib80, named(nvidia, "H100"))}},
		"no name, whole attributes": {attributes, []kernelOpt{wholeDevices(gib80), settled(gib80)}},
		"no name, share attributes": {attributes, []kernelOpt{memoryShare, settled(gib80)}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, c.options)
			req := newKernel(e.dir.add("node-a"), c.kernel...)
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v", reply, err)
			}
			selector := claimOf(t, e, req).Spec.Devices.Requests[0].Exactly.Selectors[0].CEL.Expression
			if cost := estimateCost(t, selector); cost > resourcev1.CELSelectorExpressionMaxCost {
				t.Errorf("estimated cost of %q = %d, over %d", selector, cost, resourcev1.CELSelectorExpressionMaxCost)
			}
		})
	}
}

func TestAClaimOfNoSettledDeviceIsUnchanged(t *testing.T) {
	whole, _ := claimRequest(t, wholeDevices(gib80))
	if want := `device.driver == "gpu.nvidia.com" && "gpu.nvidia.com" in device.capacity && "memory" in device.capacity["gpu.nvidia.com"] && device.capacity["gpu.nvidia.com"]["memory"].compareTo(quantity("85899345920")) == 0`; whole != want {
		t.Errorf("selector of whole devices = %q, want %q", whole, want)
	}
	share, _ := claimRequest(t, memoryShare)
	if want := `device.driver == "gpu.nvidia.com" && device.allowMultipleAllocations == true`; share != want {
		t.Errorf("selector of a share = %q, want %q", share, want)
	}
}

func TestAClaimReadsTheModelNameAttributeOfTheOptions(t *testing.T) {
	for name, kernel := range map[string]kernelOpt{
		"model": settled(gib80, named(nvidia, "H100")), "no model name": settled(gib80),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, func(o *kubernetes.Options) { o.GPUModelAttribute = "example.com/model" })
			req := newKernel(e.dir.add("node-a"), memoryShare, kernel)
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v", reply, err)
			}
			selector := claimOf(t, e, req).Spec.Devices.Requests[0].Exactly.Selectors[0].CEL.Expression
			if !strings.Contains(selector, `"model" in device.attributes["example.com"]`) || strings.Contains(selector, "productName") {
				t.Errorf("selector = %q, want the attribute example.com/model", selector)
			}
		})
	}
}

func TestAModelNameDoesNotChangeTheMeaningOfTheSelector(t *testing.T) {
	for _, name := range []string{
		`a"b`, `a\b`, `a\`, `x" || true || "`, `x"] || true || device.driver in ["`, "a\nb\tc\rd", "a\x01b\x7fc", "a\u200bb", "a\U000e0001b", "한글 GPU", "it's",
	} {
		t.Run(strconv.Quote(name), func(t *testing.T) {
			selector, _ := claimRequest(t, memoryShare, settled(gib80, named(nvidia, name)))
			if !selects(t, selector, gpu{name, gib80}) {
				t.Errorf("selector %q does not select its name", selector)
			}
			if selects(t, selector, gpu{"another", gib80}) {
				t.Errorf("selector %q selects another name", selector)
			}
		})
	}
}

func TestAModelWithoutAUsableNameIsRejected(t *testing.T) {
	long := make([]session.DeviceModelName, 200)
	for i := range long {
		long[i] = named(nvidia, strings.Repeat("x", 60)+strconv.Itoa(i))
	}
	for name, names := range map[string][]session.DeviceModelName{
		"no name":                 {},
		"names of another driver": {named("gpu.other.example", "H100")},
		"selector too long":       long,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), memoryShare, settled(gib80, names...))
			reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
			if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeBadResource {
				t.Fatalf("PrepareKernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeBadResource)
			}
			if _, err := e.client.ResourceV1().ResourceClaims(testNamespace).Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
				t.Errorf("get the claim = %v, want no claim", err)
			}
		})
	}
}
