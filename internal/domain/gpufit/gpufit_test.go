package gpufit_test

import (
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
)

func h100() *devicemodel.DeviceModelID { return gpufit.ModelID(uuid.UUID{15: 1}) }
func a100() *devicemodel.DeviceModelID { return gpufit.ModelID(uuid.UUID{15: 2}) }

func gib(n int64) *big.Rat { return new(big.Rat).SetInt64(n << 30) }

// devices returns n devices of the model and memory, with ids that start at first.
func devices(first, n int, model *devicemodel.DeviceModelID, memory int64) []gpufit.Device {
	out := make([]gpufit.Device, n)
	for i := range out {
		out[i] = gpufit.Device{ID: uuid.UUID{14: 1, 15: byte(first + i)}, Memory: gib(memory)}
		if model != nil {
			out[i].Model = model.UUID()
		}
	}
	return out
}

// shareable returns the devices as ones several claims can share.
func shareable(list []gpufit.Device) []gpufit.Device {
	for i := range list {
		list[i].Shareable = true
	}
	return list
}

func node(holds []gpufit.Hold, lists ...[]gpufit.Device) gpufit.Node {
	var all []gpufit.Device
	for _, l := range lists {
		all = append(all, l...)
	}
	return gpufit.NewNode(entity.AgentID{}, all, holds)
}

func whole(n int32) gpufit.Request { return gpufit.Request{Devices: n} }

func share(memory int64) gpufit.Request { return gpufit.Request{Memory: gib(memory)} }

func of(model *devicemodel.DeviceModelID, r gpufit.Request) gpufit.Request {
	r.Model = model
	return r
}

func TestWholeDevicesLeaveTheFreeCount(t *testing.T) {
	n := node([]gpufit.Hold{{Devices: 3, Memory: gib(240), Model: h100().UUID(), DeviceMemory: gib(80)}}, devices(0, 8, h100(), 80))
	if got := n.Groups[0].Free(); got != 5 || n.Unrecorded {
		t.Errorf("Free() = %d, unrecorded %v, want 5 and false", got, n.Unrecorded)
	}
}

func TestSharesTakeTheCeilingOfTheirSum(t *testing.T) {
	hold := func(memory int64) gpufit.Hold {
		return gpufit.Hold{Memory: gib(memory), Model: h100().UUID(), DeviceMemory: gib(80)}
	}
	n := node([]gpufit.Hold{hold(50), hold(40)}, shareable(devices(0, 4, h100(), 80)))
	g := n.Groups[0]
	if g.Free() != 2 || g.ShareableFree.Cmp(gib(230)) != 0 {
		t.Errorf("Free() = %d, ShareableFree = %s, want 2 and 230 GiB", g.Free(), g.ShareableFree)
	}
}

func TestAGoneDeviceIsNotCounted(t *testing.T) {
	// The kernel got device 0 and a device that is gone.
	n := node([]gpufit.Hold{{Devices: 2, Memory: gib(160), Model: h100().UUID(), DeviceMemory: gib(80), Received: []gpufit.Received{
		{DeviceID: uuid.UUID{14: 1}, Memory: gib(80)}, {DeviceID: uuid.UUID{14: 9}, Memory: gib(80)},
	}}}, devices(0, 3, h100(), 80))
	if g := n.Groups[0]; g.Total != 3 || g.Free() != 2 || n.Unrecorded {
		t.Errorf("total = %d, free = %d, unrecorded %v, want 3, 2 and false", g.Total, g.Free(), n.Unrecorded)
	}
}

// A kernel that got devices of two models has no model; each device counts in its own group.
func TestReceivedDevicesCountInTheirOwnGroup(t *testing.T) {
	n := node([]gpufit.Hold{{Devices: 2, Memory: gib(120), Received: []gpufit.Received{
		{DeviceID: uuid.UUID{14: 1}, Memory: gib(80)}, {DeviceID: uuid.UUID{14: 1, 15: 2}, Memory: gib(40)},
	}}}, devices(0, 2, h100(), 80), devices(2, 2, a100(), 40))
	if len(n.Groups) != 2 || n.Groups[0].Free() != 1 || n.Groups[1].Free() != 1 || n.Unrecorded {
		t.Errorf("node = %+v, want 1 free in each group", n)
	}
}

func TestAHoldWithNoRecordMarksTheNode(t *testing.T) {
	n := node([]gpufit.Hold{{Devices: 1, Memory: gib(80)}}, devices(0, 2, h100(), 80))
	if g := n.Groups[0]; !n.Unrecorded || g.Total != 2 || g.Free() != 0 || g.ShareableFree.Sign() != 0 {
		t.Errorf("node = %+v, want unrecorded with 2 devices and nothing free", n)
	}
}

// One group of 80 GiB with a device that cannot be shared and one that can.
func mixedSharing(holds ...gpufit.Hold) gpufit.Node {
	return node(holds, devices(0, 1, h100(), 80), shareable(devices(1, 1, h100(), 80)))
}

// A node with a GPU held by a kernel with no record of its group or devices.
func unrecorded(lists ...[]gpufit.Device) gpufit.Node {
	return node([]gpufit.Hold{{Devices: 1, Memory: gib(80)}}, lists...)
}

func TestPlace(t *testing.T) {
	mixed := node(nil, devices(0, 1, h100(), 80), devices(1, 1, a100(), 40))
	unnamed := node(nil, devices(0, 2, nil, 80))
	shared := node(nil, shareable(devices(0, 2, h100(), 80)))
	exclusive := node(nil, devices(0, 2, h100(), 80))
	// The held kernel has a group and no recorded device.
	held := mixedSharing(gpufit.Hold{Devices: 1, Memory: gib(80), Model: h100().UUID(), DeviceMemory: gib(80)})
	for name, tc := range map[string]struct {
		node gpufit.Node
		reqs []gpufit.Request
		// want is the model of each choice; nil means the requests are refused.
		want []*devicemodel.DeviceModelID
	}{
		"two devices of no chosen model are one group":   {mixed, []gpufit.Request{whole(2)}, nil},
		"unnamed devices meet a request without a model": {unnamed, []gpufit.Request{whole(2)}, []*devicemodel.DeviceModelID{nil}},
		"unnamed devices do not meet a chosen model":     {unnamed, []gpufit.Request{of(h100(), whole(1))}, nil},
		"share of a shareable device":                    {shared, []gpufit.Request{share(80)}, []*devicemodel.DeviceModelID{h100()}},
		"share over one device":                          {shared, []gpufit.Request{share(81)}, nil},
		"share with no shareable device":                 {exclusive, []gpufit.Request{share(1)}, nil},
		"an earlier kernel takes its share":              {shared, []gpufit.Request{share(80), share(80), share(1)}, nil},
		"an earlier kernel takes its devices":            {exclusive, []gpufit.Request{whole(1), whole(2)}, nil},
		"whole devices leave no shareable memory":        {shared, []gpufit.Request{whole(2), share(1)}, nil},
		"a whole device and a share of a mixed group": {
			mixedSharing(), []gpufit.Request{whole(1), share(80)},
			[]*devicemodel.DeviceModelID{h100(), h100()},
		},
		"a share beside an unrecorded device":          {held, []gpufit.Request{share(80)}, []*devicemodel.DeviceModelID{h100()}},
		"a device beside an unrecorded device":         {held, []gpufit.Request{whole(1)}, []*devicemodel.DeviceModelID{h100()}},
		"no room for both beside an unrecorded device": {held, []gpufit.Request{whole(1), share(80)}, nil},
		"no whole device on an unrecorded node":        {unrecorded(devices(0, 1, h100(), 80)), []gpufit.Request{whole(1)}, nil},
		"no share on an unrecorded node":               {unrecorded(shareable(devices(0, 1, h100(), 80))), []gpufit.Request{share(1)}, nil},
		"nothing of a mixed group on an unrecorded node": {
			unrecorded(devices(0, 2, h100(), 80), shareable(devices(2, 2, h100(), 80))),
			[]gpufit.Request{whole(1), share(1)}, nil,
		},
		"a kernel with no GPU on an unrecorded node": {
			unrecorded(devices(0, 1, h100(), 80)), []gpufit.Request{{}}, []*devicemodel.DeviceModelID{nil},
		},
		"kernels of two models": {
			mixed, []gpufit.Request{of(a100(), whole(1)), of(h100(), whole(1))},
			[]*devicemodel.DeviceModelID{a100(), h100()},
		},
		"the kernel with fewer groups goes first": {
			mixed, []gpufit.Request{whole(1), of(a100(), whole(1))},
			[]*devicemodel.DeviceModelID{h100(), a100()},
		},
		"less memory first": {mixed, []gpufit.Request{whole(1)}, []*devicemodel.DeviceModelID{a100()}},
		"a named model before an unnamed one": {
			node(nil, devices(0, 2, nil, 80), devices(2, 1, h100(), 80)),
			[]gpufit.Request{whole(1)}, []*devicemodel.DeviceModelID{h100()},
		},
		"more free devices first": {
			node(nil, devices(0, 1, h100(), 80), devices(1, 2, a100(), 80)),
			[]gpufit.Request{whole(1)}, []*devicemodel.DeviceModelID{a100()},
		},
		"then the id": {
			node(nil, devices(0, 1, a100(), 80), devices(1, 1, h100(), 80)),
			[]gpufit.Request{whole(1)}, []*devicemodel.DeviceModelID{h100()},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := gpufit.Place(tc.node, tc.reqs)
			if ok != (tc.want != nil) {
				t.Fatalf("placed = %v, choices %+v, want placed %v", ok, got.Choices, tc.want != nil)
			}
			for i, want := range tc.want {
				model := got.Choices[i].Model
				if (model == nil) != (want == nil) || (model != nil && *model != *want) {
					t.Errorf("choice %d = %v, want %v", i, model, want)
				}
			}
		})
	}
}

func TestPickPassesOverAnUnrecordedNode(t *testing.T) {
	nodes := []gpufit.Node{unrecorded(devices(0, 2, h100(), 80)), node(nil, devices(0, 1, h100(), 80))}
	if got, ok := gpufit.Pick(nodes, []gpufit.Request{whole(1)}); !ok || got.Index != 1 {
		t.Errorf("Pick() = %+v, %v, want node 1", got, ok)
	}
}

func TestPickTakesTheFirstNodeThatMeetsAndLeavesTheNodesAsTheyAre(t *testing.T) {
	nodes := []gpufit.Node{node(nil, devices(0, 1, h100(), 80)), node(nil, devices(0, 2, h100(), 80))}
	got, ok := gpufit.Pick(nodes, []gpufit.Request{whole(2), {}})
	if !ok || got.Index != 1 || got.Choices[1].Memory != nil {
		t.Fatalf("Pick() = %+v, %v, want node 1 and no group for the second kernel", got, ok)
	}
	if got.Left.Groups[0].Free() != 0 || nodes[1].Groups[0].Free() != 2 {
		t.Errorf("left = %d, node = %d, want 0 and 2", got.Left.Groups[0].Free(), nodes[1].Groups[0].Free())
	}
}

// Of one memory the named models come first, and a count adds the groups of the nodes.
func TestSumAddsTheNodesInAFixedOrder(t *testing.T) {
	one := node(nil, devices(0, 2, nil, 80), devices(10, 1, a100(), 80))
	two := node(nil, devices(20, 3, a100(), 80), devices(30, 1, h100(), 40))
	got := gpufit.Sum([]gpufit.Node{one, two})
	if len(got) != 3 || *got[0].Model != *h100() || *got[1].Model != *a100() || got[1].Total != 4 || got[1].Free != 4 || got[2].Model != nil {
		t.Errorf("counts = %+v", got)
	}
}

func TestMeasureCountsWhatTheNodeLacks(t *testing.T) {
	// 2 of the 4 H100 are held; the A100 cannot be shared.
	n := node([]gpufit.Hold{{Devices: 2, Memory: gib(160), Model: h100().UUID(), DeviceMemory: gib(80)}},
		shareable(devices(0, 4, h100(), 80)), devices(4, 1, a100(), 40))
	for name, tc := range map[string]struct {
		target       *devicemodel.DeviceModelID
		reqs         []gpufit.Request
		h100, a100   int32
		memory, over int64
	}{
		"whole devices over the free ones":   {h100(), []gpufit.Request{of(h100(), whole(4))}, 2, 0, 320, 0},
		"two kernels do not count one twice": {h100(), []gpufit.Request{whole(2), whole(2)}, 2, 0, 320, 0},
		"a kernel of no model takes another": {h100(), []gpufit.Request{of(h100(), whole(4)), whole(1)}, 2, 0, 360, 0},
		"it is short of the target else":     {a100(), []gpufit.Request{whole(3)}, 0, 2, 120, 0},
		"a share no device holds":            {h100(), []gpufit.Request{share(90)}, 1, 0, 90, 10},
		"a share with no shareable device":   {a100(), []gpufit.Request{of(a100(), share(10))}, 0, 1, 10, 10},
	} {
		got := gpufit.Measure(n, tc.target, tc.reqs)
		short := map[devicemodel.DeviceModelID]int32{}
		for _, s := range got.Short {
			short[*s.Model] = s.Devices
		}
		if short[*h100()] != tc.h100 || short[*a100()] != tc.a100 || got.Memory.Cmp(gib(tc.memory)) != 0 || got.Over.Cmp(gib(tc.over)) != 0 {
			t.Errorf("%s: Measure() = %+v, memory %s, over %s", name, got, got.Memory, got.Over)
		}
	}
}
