package scalar_test

import (
	"bytes"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
)

func TestDate(t *testing.T) {
	for in, ok := range map[any]bool{"2026-01-31": true, "2026-02-30": false, "2026-1-3": false, "": false, 3: false} {
		var d scalar.Date
		if err := d.UnmarshalGQL(in); (err == nil) != ok {
			t.Errorf("%v: err = %v, want ok %v", in, err, ok)
		}
	}
	var b bytes.Buffer
	scalar.Date("2026-01-31").MarshalGQL(&b)
	if b.String() != `"2026-01-31"` {
		t.Fatalf("marshal = %s", b.String())
	}
}

func TestDecimal(t *testing.T) {
	for in, ok := range map[any]bool{"1": true, "-1.50": true, "0.5": true, "1.": false, ".5": false, "1e3": false, "abc": false, "": false, 1.5: false} {
		var d scalar.Decimal
		if err := d.UnmarshalGQL(in); (err == nil) != ok {
			t.Errorf("%v: err = %v, want ok %v", in, err, ok)
		}
	}
}
