package metric_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/metric"
)

type matcher string

func (m matcher) String() string { return string(m) }

func TestAttachAddsAConditionOnceAndKeepsTheMatchers(t *testing.T) {
	got := metric.Attach([]matcher{`a="1"`, `b="other"`}, []matcher{`a="1"`, `b="2"`, `b="2"`})
	if want := []matcher{`a="1"`, `b="other"`, `b="2"`}; !slices.Equal(got, want) {
		t.Errorf("matchers = %v, want %v", got, want)
	}
}
