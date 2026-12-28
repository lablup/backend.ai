package deployment

import (
	"slices"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// SlotLayers are the slots of the preset of a revision and of its request.
type SlotLayers struct {
	Preset  []SlotInput
	Request []SlotInput
}

// ConvertRevisionSlots fills the request from the preset by slot name and converts the GPU input
// by the rules of the session create (resourceopts.ConvertGPUSlots). A request that names a GPU
// slot, of any quantity, takes no GPU slot of the preset, also when the units differ. A request or a preset
// whose slots are all dropped keeps cuda.mem 0: the replica session of a revision with no slot
// would take the slots of a session profile.
func ConvertRevisionSlots(op errcode.Operation, in SlotLayers, unitMemory int64) (resourceopts.GPUInput, error) {
	gpu := func(s SlotInput) bool { return resourceopts.IsGPUSlot(s.SlotName) }
	named := make(map[string]bool, len(in.Request))
	for _, s := range in.Request {
		named[s.SlotName] = true
	}
	ownGPU := slices.ContainsFunc(in.Request, gpu)
	var slots []SlotInput
	for _, s := range in.Preset {
		if !named[s.SlotName] && (!ownGPU || !gpu(s)) {
			slots = append(slots, s)
		}
	}
	out, err := resourceopts.ConvertGPUSlots(append(slots, in.Request...), unitMemory)
	if err != nil {
		return resourceopts.GPUInput{}, invalid(op, err.Error())
	}
	if len(out.Slots) == 0 && len(in.Preset)+len(in.Request) > 0 {
		out.Slots = []SlotInput{{SlotName: resourceopts.SlotCudaMem, Quantity: "0"}}
	}
	return out, nil
}

// RequestedGPU is the GPU a request writes, for the rule of a required slot: its GPU slots, with
// cuda.mem 0 where it writes a GPU and no cuda.mem. ConvertRevisionSlots drops a GPU of 0, which
// stays a request of cuda.mem 0 beside the other slots, as in the session create.
func RequestedGPU(request []SlotInput) []SlotInput {
	var out []SlotInput
	for _, s := range request {
		if resourceopts.IsGPUSlot(s.SlotName) {
			out = append(out, s)
		}
	}
	if len(out) > 0 && !slices.ContainsFunc(out, func(s SlotInput) bool { return s.SlotName == resourceopts.SlotCudaMem }) {
		out = append(out, SlotInput{SlotName: resourceopts.SlotCudaMem, Quantity: "0"})
	}
	return out
}
