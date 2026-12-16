package kernel_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestHasState(t *testing.T) {
	running := "running"
	state := &query.EnumFilter[string]{Equals: &running}
	for name, tc := range map[string]struct {
		f    kernel.Filter
		want bool
	}{
		"empty":         {kernel.Filter{}, false},
		"top level":     {kernel.Filter{State: state}, true},
		"in AND":        {kernel.Filter{And: []kernel.Filter{{State: state}}}, true},
		"in nested NOT": {kernel.Filter{Or: []kernel.Filter{{Not: []kernel.Filter{{State: state}}}}}, true},
		"result only":   {kernel.Filter{Result: &query.EnumFilter[string]{Equals: &running}}, false},
	} {
		if got := tc.f.HasState(); got != tc.want {
			t.Errorf("%s: HasState = %v, want %v", name, got, tc.want)
		}
	}
}
