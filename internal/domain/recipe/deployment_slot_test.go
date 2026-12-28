package recipe_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestDeploymentSlotRefusal(t *testing.T) {
	for _, kind := range []recipe.Kind{recipe.KindSession, recipe.KindDeployment, recipe.KindModelDeployment} {
		for _, slot := range []string{"cuda.mem", "cuda.shares", "cuda.device"} {
			for _, quantity := range []string{"0", "1"} {
				slots := `[{"slotName":"` + slot + `","quantity":"` + quantity + `"}]`
				raw := `{"resources":` + slots + `}`
				if kind != recipe.KindSession {
					raw = `{"initialRevision":{"resourceSlots":` + slots + `}}`
				}
				settings, err := recipe.Parse(kind, []byte(raw))
				require.NoError(t, err)
				want := ""
				if kind != recipe.KindSession && slot != "cuda.mem" {
					want = "a deployment takes no " + slot + ": write the GPU as cuda.mem"
				}
				require.Equal(t, want, recipe.DeploymentSlotRefusal(settings), "%s %s %s", kind, slot, quantity)
			}
		}
	}
}
