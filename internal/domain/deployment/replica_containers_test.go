package deployment_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestAReplicaOfSeveralContainersNeedsAnEnvironmentThatRunsOne(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		size         int32
		oneContainer bool
		refused      bool
	}{
		"one container":                {size: 1, oneContainer: true},
		"two containers":               {size: 2, oneContainer: true, refused: true},
		"an environment that runs two": {size: 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := deployment.CheckReplicaContainers(errcode.Create, tc.size, tc.oneContainer)
			if (err != nil) != tc.refused {
				t.Errorf("error = %v, refused = %t", err, tc.refused)
			}
		})
	}
}
