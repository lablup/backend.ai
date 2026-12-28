package deployment_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func inputs(kv ...string) []deployment.SlotInput {
	var out []deployment.SlotInput
	for i := 0; i < len(kv); i += 2 {
		out = append(out, deployment.SlotInput{SlotName: kv[i], Quantity: kv[i+1]})
	}
	return out
}

func TestConvertRevisionSlots(t *testing.T) {
	const unit = int64(1) << 30
	for name, tc := range map[string]struct {
		preset, request []deployment.SlotInput
		want            []deployment.SlotInput
		devices         int32
		refused         bool
	}{
		"shares":                    {nil, inputs("cuda.shares", "1.5"), inputs("cuda.mem", "1610612736"), 0, false},
		"devices drop preset mem":   {inputs("cpu", "1", "cuda.mem", "5"), inputs("cuda.device", "1"), inputs("cpu", "1", "cuda.mem", "0"), 1, false},
		"mem drops preset shares":   {inputs("cuda.shares", "1"), inputs("cuda.mem", "5"), inputs("cuda.mem", "5"), 0, false},
		"zero GPU drops preset GPU": {inputs("cuda.mem", "5"), inputs("cuda.device", "0"), inputs("cuda.mem", "0"), 0, false},
		"zero GPU with another":     {nil, inputs("cpu", "1", "cuda.device", "0"), inputs("cpu", "1"), 0, false},
		"preset of zero GPU":        {inputs("cuda.device", "0"), nil, inputs("cuda.mem", "0"), 0, false},
		"preset GPU stays":          {inputs("cuda.mem", "5"), inputs("cpu", "2"), inputs("cuda.mem", "5", "cpu", "2"), 0, false},
		"combined":                  {nil, inputs("cuda.device", "1", "cuda.shares", "1"), nil, 0, true},
		"fractional device":         {nil, inputs("cuda.device", "0.5"), nil, 0, true},
	} {
		got, err := deployment.ConvertRevisionSlots(errcode.Create, deployment.SlotLayers{Preset: tc.preset, Request: tc.request}, unit)
		if errors.Is(err, errcode.InvalidInput) != tc.refused || (err != nil) != tc.refused {
			t.Errorf("%s: %v, want refused = %v", name, err, tc.refused)
			continue
		}
		if !tc.refused && (!slices.Equal(got.Slots, tc.want) || got.Devices != tc.devices) {
			t.Errorf("%s: %v, %d devices, want %v, %d", name, got.Slots, got.Devices, tc.want, tc.devices)
		}
	}
}
