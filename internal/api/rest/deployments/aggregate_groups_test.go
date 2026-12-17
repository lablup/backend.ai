package deploymentsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
)

func TestStrategyGroupAcceptsIncludeNull(t *testing.T) {
	for _, v := range []bool{true, false} {
		got, err := aggregateGroups(&gen.DeploymentGroupBy{Strategy: &gen.StringGroup{IncludeNull: &v}})
		if err != nil || len(got) != 1 {
			t.Errorf("include_null %v: %+v, %v", v, got, err)
		}
	}
}
