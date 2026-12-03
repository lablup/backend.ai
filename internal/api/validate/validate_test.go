package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type part struct {
	Label string `json:"label" validate:"min=1,max=16"`
}

type input struct {
	Name   string            `json:"name" validate:"min=1,max=64"`
	Note   *string           `json:"note,omitempty" validate:"omitnil,max=10"`
	Size   *int              `json:"size,omitempty" validate:"omitnil,min=1,max=100"`
	Parts  []*part           `json:"parts,omitempty" validate:"omitnil,max=3,dive"`
	Owner  *part             `json:"owner,omitempty"`
	Labels map[string]string `json:"labels,omitempty" validate:"omitnil,dive,max=3"`
}

func fields(t *testing.T, err error) []validate.FieldError {
	t.Helper()
	if err == nil {
		return nil
	}
	var e *errcode.Error
	if !errors.As(err, &e) || e.Kind != errcode.InvalidInput || e.Code() != "request_validate_bad-request" {
		t.Fatalf("error = %v, want request_validate_bad-request", err)
	}
	var ve *validate.Error
	if !errors.As(err, &ve) {
		t.Fatalf("error %v wraps no *validate.Error", err)
	}
	return ve.Fields
}

func TestCheckLengthBoundaries(t *testing.T) {
	v := validate.New()
	tests := []struct {
		name string
		in   string
		want []validate.FieldError
	}{
		{"length 0", "", []validate.FieldError{{Field: "name", Rule: "min", Param: "1"}}},
		{"length 1", "a", nil},
		{"length max", strings.Repeat("a", 64), nil},
		{"length max+1", strings.Repeat("a", 65), []validate.FieldError{{Field: "name", Rule: "max", Param: "64"}}},
		{"hangul max counts characters", strings.Repeat("가", 64), nil},
		{"hangul max+1", strings.Repeat("가", 65), []validate.FieldError{{Field: "name", Rule: "max", Param: "64"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fields(t, v.Check("", input{Name: tt.in}))
			if len(got) != len(tt.want) || (len(got) == 1 && got[0] != tt.want[0]) {
				t.Fatalf("fields = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckAbsentNullAndEmpty(t *testing.T) {
	v := validate.New()
	empty := ""
	tests := []struct {
		name string
		in   input
		want []validate.FieldError
	}{
		{"optional fields absent or null", input{Name: "a"}, nil},
		{"empty list", input{Name: "a", Parts: []*part{}}, nil},
		{"null list element is skipped", input{Name: "a", Parts: []*part{nil}}, nil},
		{"empty map", input{Name: "a", Labels: map[string]string{}}, nil},
		{"optional given an empty value is checked by its rule", input{Name: "a", Note: &empty}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fields(t, v.Check("", tt.in)); len(got) != 0 {
				t.Fatalf("fields = %v, want none", got)
			}
		})
	}
}

func TestCheckPathsAndSeveralFailures(t *testing.T) {
	v := validate.New()
	long := "0123456789a"
	size := 0
	in := &input{
		Name:  "",
		Note:  &long,
		Size:  &size,
		Parts: []*part{{Label: "ok"}, {Label: ""}, {Label: strings.Repeat("x", 17)}},
		Owner: &part{Label: ""},
	}
	got := fields(t, v.Check("", in))
	want := []validate.FieldError{
		{Field: "name", Rule: "min", Param: "1"},
		{Field: "note", Rule: "max", Param: "10"},
		{Field: "owner.label", Rule: "min", Param: "1"},
		{Field: "parts[1].label", Rule: "min", Param: "1"},
		{Field: "parts[2].label", Rule: "max", Param: "16"},
		{Field: "size", Rule: "min", Param: "1"},
	}
	if len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("fields[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestCheckListOverTheLimit(t *testing.T) {
	v := validate.New()
	got := fields(t, v.Check("", input{Name: "a", Parts: []*part{{Label: "a"}, {Label: "b"}, {Label: "c"}, {Label: "d"}}}))
	if len(got) != 1 || got[0] != (validate.FieldError{Field: "parts", Rule: "max", Param: "3"}) {
		t.Fatalf("fields = %v", got)
	}
}

func TestCheckPrefixAndList(t *testing.T) {
	v := validate.New()
	got := fields(t, v.Check("items", []input{{Name: "a"}, {Name: ""}}))
	if len(got) != 1 || got[0].Field != "items[1].name" {
		t.Fatalf("fields = %v", got)
	}
	got = fields(t, v.Check("arg", &input{}))
	if len(got) != 1 || got[0].Field != "arg.name" {
		t.Fatalf("fields = %v", got)
	}
}

func TestCheckRejectsNUL(t *testing.T) {
	v := validate.New()
	nul := "a\x00b"
	tests := []struct {
		name  string
		in    any
		field string
	}{
		{"field", input{Name: "a\x00"}, "name"},
		{"optional field", input{Name: "a", Note: &nul}, "note"},
		{"list element", input{Name: "a", Parts: []*part{{Label: "\x00"}}}, "parts[0].label"},
		{"nested object", input{Name: "a", Owner: &part{Label: "x\x00"}}, "owner.label"},
		{"map value", input{Name: "a", Labels: map[string]string{"k": "\x00"}}, "labels[*]"},
		{"map key", input{Name: "a", Labels: map[string]string{"\x00": "v"}}, "labels[*]"},
		{"bare string", nul, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fields(t, v.Check("", tt.in))
			if len(got) == 0 || got[len(got)-1].Rule != validate.RuleNUL || got[len(got)-1].Field != tt.field {
				t.Fatalf("fields = %v, want the rule nul on %q", got, tt.field)
			}
		})
	}
}

func TestCheckNamesNoInput(t *testing.T) {
	v := validate.New()
	secret := "hunter2-" + strings.Repeat("s", 70)
	err := v.Check("", input{
		Name:   secret,
		Labels: map[string]string{"key-" + secret: "value-" + secret},
	})
	if err == nil {
		t.Fatal("want an error")
	}
	if text := err.Error(); strings.Contains(text, "hunter2") {
		t.Fatalf("the error text shows the input: %s", text)
	}
	for _, f := range fields(t, err) {
		if strings.Contains(f.Field+f.Rule+f.Param, "hunter2") {
			t.Fatalf("a field error shows the input: %v", f)
		}
	}
}
