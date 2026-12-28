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
// slot, of any quantity, takes no GPU slot of the preset, also when the units differ.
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
	return out, nil
}
