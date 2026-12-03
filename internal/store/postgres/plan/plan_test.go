package plan_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/store/postgres/plan"
)

func TestSeqScans(t *testing.T) {
	tests := []struct {
		name string
		plan string
		want []string
	}{
		{"top", `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"a"}}]`, []string{"a"}},
		{"one level", `[{"Plan":{"Node Type":"Sort","Plans":[{"Node Type":"Seq Scan","Relation Name":"a"}]}}]`, []string{"a"}},
		{"three levels", `[{"Plan":{"Node Type":"Update","Plans":[{"Node Type":"Nested Loop","Plans":[{"Node Type":"Limit","Plans":[{"Node Type":"Seq Scan","Relation Name":"a"}]}]}]}}]`, []string{"a"}},
		{"several", `[{"Plan":{"Node Type":"Hash Join","Plans":[{"Node Type":"Seq Scan","Relation Name":"a"},{"Node Type":"Hash","Plans":[{"Node Type":"Seq Scan","Relation Name":"b"}]}]}}]`, []string{"a", "b"}},
		{"index only", `[{"Plan":{"Node Type":"Nested Loop","Plans":[{"Node Type":"Index Scan","Relation Name":"a"},{"Node Type":"Index Only Scan","Relation Name":"b"}]}}]`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := plan.SeqScans([]byte(tt.plan))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("SeqScans = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSeqScansRejectsBadJSON(t *testing.T) {
	if _, err := plan.SeqScans([]byte("not json")); err == nil {
		t.Error("SeqScans(bad json) error = nil, want an error")
	}
}
