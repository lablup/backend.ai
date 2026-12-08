package transitionhistoryrest_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/transitionhistory/gen"
	"github.com/lablup/backend.ai/internal/domain/history"
)

// The length limit of the target type in the schema, which code generation puts in the
// validate tag, is the size of the column that holds it.
func TestTargetTypeLimitEqualsTheGoConstant(t *testing.T) {
	f, ok := reflect.TypeFor[gen.TransitionHistoryTargetInput]().FieldByName("Type")
	if !ok {
		t.Fatal("no Type field")
	}
	want := "min=1,max=" + strconv.Itoa(history.MaxTargetTypeLength)
	if got := f.Tag.Get("validate"); got != want {
		t.Fatalf("validate tag = %q, want %q (history.MaxTargetTypeLength)", got, want)
	}
}
