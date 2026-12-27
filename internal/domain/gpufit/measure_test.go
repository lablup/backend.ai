package gpufit_test

import (
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
)

func model(n byte) *devicemodel.DeviceModelID { return gpufit.ModelID(uuid.UUID{15: n}) }

func lacksNothing(l gpufit.Lack) bool {
	return len(l.Short) == 0 && l.Whole == 0 && l.Over.Sign() == 0
}

func TestMeasureLacksNothingWhenTheRequestsArePlaced(t *testing.T) {
	n := node(nil, shareable(devices(0, 1, a100(), 40)), devices(1, 1, h100(), 80))
	got := gpufit.Measure(n, a100(), []gpufit.Request{whole(1), share(10)})
	if !lacksNothing(got) || got.Memory.Cmp(gib(90)) != 0 {
		t.Errorf("Measure() = %+v, memory %s, want 90 GiB and nothing lacking", got, got.Memory)
	}
}

func TestMeasureLacksWhenThePlacementFails(t *testing.T) {
	// The smallest group takes the share, which leaves two free devices for three kernels.
	n := node([]gpufit.Hold{{Memory: gib(10), Model: model(2).UUID(), DeviceMemory: gib(80)}},
		shareable(devices(0, 1, model(1), 40)), shareable(devices(1, 1, model(2), 80)),
		devices(2, 1, model(3), 96), devices(3, 1, model(4), 128))
	reqs := []gpufit.Request{whole(1), whole(1), whole(1), share(10)}
	if _, ok := gpufit.Place(n, reqs); ok {
		t.Fatal("Place() = true, want the kernels not placed")
	}
	if got := gpufit.Measure(n, model(1), reqs); lacksNothing(got) {
		t.Errorf("Measure() = %+v, want a device lacking", got)
	}
}

func TestMeasureAgreesWithPlace(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var lists [][]gpufit.Device
		var holds []gpufit.Hold
		first := 0
		for i := range 1 + random.IntN(3) {
			count, memory := 1+random.IntN(3), int64(40*(1+random.IntN(2)))
			list := devices(first, count, model(byte(i+1)), memory)
			first += count
			if random.IntN(2) == 0 {
				list = shareable(list)
				if random.IntN(2) == 0 {
					holds = append(holds, gpufit.Hold{Memory: gib(int64(10 * (1 + random.IntN(3)))), Model: model(byte(i + 1)).UUID(), DeviceMemory: gib(memory)})
				}
			}
			lists = append(lists, list)
		}
		reqs := make([]gpufit.Request, 1+random.IntN(4))
		for i := range reqs {
			if random.IntN(2) == 0 {
				reqs[i] = whole(int32(1 + random.IntN(3)))
			} else {
				reqs[i] = share(int64(10 * (1 + random.IntN(6))))
			}
			if random.IntN(3) == 0 {
				reqs[i] = of(model(byte(1+random.IntN(3))), reqs[i])
			}
		}
		n := node(holds, lists...)
		_, placed := gpufit.Place(n, reqs)
		for target := range byte(3) {
			if got := gpufit.Measure(n, model(target+1), reqs); lacksNothing(got) != placed {
				t.Fatalf("Measure() = %+v, Place() = %v for %+v on %+v", got, placed, reqs, n)
			}
		}
	}
}
