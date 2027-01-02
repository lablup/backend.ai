package executionenvironment_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

func TestOnlyAPlacingEnvironmentWithoutSeveralContainersRunsOne(t *testing.T) {
	t.Parallel()
	for c, want := range map[executionenvironment.Capabilities]bool{
		{}:                     false,
		{PlacesReplicas: true}: true,
		{PlacesReplicas: true, MultiContainerReplicas: true}: false,
	} {
		if got := c.OneContainerReplicas(); got != want {
			t.Errorf("%+v = %t, want %t", c, got, want)
		}
	}
}
