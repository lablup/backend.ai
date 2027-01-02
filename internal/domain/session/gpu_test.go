package session_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

const gib = int64(1) << 30

func slots(kv ...string) []session.SlotInput {
	var out []session.SlotInput
	for i := 0; i < len(kv); i += 2 {
		out = append(out, session.SlotInput{SlotName: kv[i], Quantity: kv[i+1]})
	}
	return out
}

func TestSharesBecomeMemoryOfTheUnit(t *testing.T) {
	r, err := session.ConvertGPUSlots(slots("cpu", "2", "cuda.shares", "1.5", "mem", "4"), 2*gib)
	got, devices := r.Slots, r.Devices
	if err != nil || devices != 0 {
		t.Fatalf("ConvertGPUSlots = %v, %d, %v", got, devices, err)
	}
	if want := slots("cpu", "2", "cuda.mem", "3221225472", "mem", "4"); !slices.Equal(got, want) {
		t.Errorf("slots = %v, want %v in the order of the request", got, want)
	}
}

func TestDevicesBecomeWholeDevicesAndNoMemory(t *testing.T) {
	r, err := session.ConvertGPUSlots(slots("cpu", "2", "cuda.device", "2.000000"), 2*gib)
	got, devices := r.Slots, r.Devices
	if err != nil || devices != 2 {
		t.Fatalf("ConvertGPUSlots = %v, %d, %v", got, devices, err)
	}
	if want := slots("cpu", "2", "cuda.mem", "0"); !slices.Equal(got, want) {
		t.Errorf("slots = %v, want %v", got, want)
	}
}

func TestMemoryStaysAndNoGPUStaysNone(t *testing.T) {
	r, err := session.ConvertGPUSlots(slots("cuda.mem", "1073741824"), 2*gib)
	got, devices := r.Slots, r.Devices
	if err != nil || devices != 0 || !slices.Equal(got, slots("cuda.mem", "1073741824")) {
		t.Errorf("ConvertGPUSlots = %v, %d, %v", got, devices, err)
	}
	r, err = session.ConvertGPUSlots(slots("cpu", "1"), 2*gib)
	got, devices = r.Slots, r.Devices
	if err != nil || devices != 0 || !slices.Equal(got, slots("cpu", "1")) {
		t.Errorf("no GPU: ConvertGPUSlots = %v, %d, %v", got, devices, err)
	}
}

func TestAnInputOfZeroIsNoRequest(t *testing.T) {
	r, err := session.ConvertGPUSlots(slots("cuda.device", "0", "cuda.shares", "0", "cuda.mem", "1024"), 2*gib)
	got, devices := r.Slots, r.Devices
	if err != nil || devices != 0 || !slices.Equal(got, slots("cuda.mem", "1024")) {
		t.Errorf("ConvertGPUSlots = %v, %d, %v, want only cuda.mem", got, devices, err)
	}
}

func TestMoreThanOneGPUInputIsRejected(t *testing.T) {
	tests := map[string][]session.SlotInput{
		"shares and device": slots("cuda.shares", "1", "cuda.device", "1"),
		"mem and shares":    slots("cuda.mem", "1", "cuda.shares", "1"),
		"mem and device":    slots("cuda.mem", "1", "cuda.device", "1"),
		"all three":         slots("cuda.mem", "1", "cuda.shares", "1", "cuda.device", "1"),
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := session.ConvertGPUSlots(in, 2*gib); err == nil {
				t.Error("the combination was accepted")
			}
		})
	}
}

func TestAnInputThatIsNotWholeIsRejected(t *testing.T) {
	tests := map[string]struct {
		in   []session.SlotInput
		unit int64
	}{
		"fractional device":  {slots("cuda.device", "1.5"), 2 * gib},
		"too many devices":   {slots("cuda.device", "65"), 2 * gib},
		"negative devices":   {slots("cuda.device", "-1"), 2 * gib},
		"fractional mem":     {slots("cuda.mem", "1.5"), 2 * gib},
		"not a number":       {slots("cuda.shares", "many"), 2 * gib},
		"negative shares":    {slots("cuda.shares", "-1"), 2 * gib},
		"not a number (mem)": {slots("cuda.mem", "x"), 2 * gib},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := session.ConvertGPUSlots(tc.in, tc.unit); err == nil {
				t.Error("the input was accepted")
			}
		})
	}
}

func TestResolveConvertsWithTheUnitOfTheGroup(t *testing.T) {
	in := session.CreateInput{KernelGroup: session.KernelGroupInput{Resources: slots("cpu", "1", "cuda.shares", "2")}}
	profiles := []session.Profile{{ImageID: imageID()}}
	p, err := in.Resolve(session.Defaults{}, profiles, "s")
	if err != nil {
		t.Fatal(err)
	}
	if want := slots("cpu", "1", "cuda.mem", "4294967296"); !slices.Equal(p.Groups[0].Resources, want) {
		t.Errorf("resources = %v, want %v with the default unit of 2 GiB", p.Groups[0].Resources, want)
	}
	p, err = in.Resolve(session.Defaults{CudaShareUnitMemory: gib}, profiles, "s")
	if err != nil || p.Groups[0].Resources[1].Quantity != "2147483648" {
		t.Errorf("resources = %v, %v, want the unit of the group, 1 GiB", p.Groups[0].Resources, err)
	}
	dev := session.CreateInput{KernelGroup: session.KernelGroupInput{Resources: slots("cuda.device", "2")}}
	p, err = dev.Resolve(session.Defaults{}, profiles, "s")
	if err != nil || p.Groups[0].CudaDevices != 2 {
		t.Errorf("devices = %d, %v, want 2", p.Groups[0].CudaDevices, err)
	}
	both := session.CreateInput{KernelGroup: session.KernelGroupInput{Resources: slots("cuda.device", "2", "cuda.shares", "1")}}
	if _, err := both.Resolve(session.Defaults{}, profiles, "s"); err == nil {
		t.Error("shares and device were accepted")
	}
}

func TestAProfileThatSetsSharesIsConverted(t *testing.T) {
	in := session.CreateInput{}
	profiles := []session.Profile{{ImageID: imageID(), Slots: slots("cuda.shares", "1")}}
	p, err := in.Resolve(session.Defaults{}, profiles, "s")
	if err != nil || p.Groups[0].Resources[0].Quantity != "2147483648" {
		t.Errorf("resources = %v, %v, want the profile's shares converted", p.Groups[0].Resources, err)
	}
}

func imageID() *entity.ImageID {
	id := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	return &id
}

func TestSharesRoundUpToWholeBytes(t *testing.T) {
	tests := map[string]struct {
		share string
		unit  int64
		want  string
	}{
		"a tenth of a share": {"0.1", 2 * gib, "214748365"},
		"exact":              {"0.5", 4, "2"},
		"half a byte":        {"0.5", 3, "2"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			r, err := session.ConvertGPUSlots(slots("cuda.shares", tc.share), tc.unit)
			if err != nil || !slices.Equal(r.Slots, slots("cuda.mem", tc.want)) {
				t.Errorf("ConvertGPUSlots = %v, %v, want cuda.mem %s", r.Slots, err, tc.want)
			}
		})
	}
}

func TestAZeroOfGPUMemoryAsksForNoGPU(t *testing.T) {
	t.Parallel()
	mem := func(q string) []session.SlotInput {
		return []session.SlotInput{{SlotName: "cpu", Quantity: "1"}, {SlotName: session.SlotCudaMem, Quantity: q}}
	}
	for _, c := range []struct {
		name  string
		group session.PlannedGroup
		want  bool
	}{
		{"no slot of a GPU", session.PlannedGroup{Resources: mem("0")[:1]}, false},
		{"a memory of 0, as of a request of 0 devices", session.PlannedGroup{Resources: mem("0")}, false},
		{"a stored memory of 0", session.PlannedGroup{Resources: mem("0.000000")}, false},
		{"a share", session.PlannedGroup{Resources: mem("1073741824")}, true},
		{"whole devices", session.PlannedGroup{Resources: mem("0"), CudaDevices: 2}, true},
	} {
		if got := c.group.AsksGPU(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
