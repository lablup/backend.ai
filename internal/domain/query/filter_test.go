package query_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestFilterIsEmpty(t *testing.T) {
	one, d := int64(1), query.Decimal("1")
	empty := ""
	cases := []struct {
		name  string
		empty bool
		got   bool
	}{
		{"string with no operator", true, query.StringFilter{}.IsEmpty()},
		{"string with an empty value", false, query.StringFilter{Equals: &empty}.IsEmpty()},
		{"string with an empty list", false, query.StringFilter{In: []string{}}.IsEmpty()},
		{"string with a case-insensitive list", false, query.StringFilter{INotIn: []string{"a"}}.IsEmpty()},
		{"int with no operator", true, query.IntFilter{}.IsEmpty()},
		{"int with an empty list", false, query.IntFilter{NotIn: []int64{}}.IsEmpty()},
		{"int with a range", false, query.IntFilter{GreaterThan: &one}.IsEmpty()},
		{"decimal with no operator", true, query.DecimalFilter{}.IsEmpty()},
		{"decimal with a range", false, query.DecimalFilter{LessThanOrEqual: &d}.IsEmpty()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.empty {
				t.Fatalf("IsEmpty = %v, want %v", c.got, c.empty)
			}
		})
	}
}
