package metricsendpoint_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
)

func TestCheck(t *testing.T) {
	for _, ok := range []metricsendpoint.Endpoint{{Port: 1, Path: "/"}, {Port: 65535, Path: strings.Repeat("a", metricsendpoint.MaxPathLength)}} {
		if err := ok.Check(); err != nil {
			t.Errorf("Check(%+v) = %v", ok, err)
		}
	}
	for _, bad := range []metricsendpoint.Endpoint{
		{Port: 0, Path: "/m"}, {Port: 65536, Path: "/m"}, {Port: 9000, Path: ""},
		{Port: 9000, Path: strings.Repeat("a", metricsendpoint.MaxPathLength+1)},
	} {
		if err := bad.Check(); err == nil {
			t.Errorf("Check(%+v) = nil, want an error", bad)
		}
	}
}
