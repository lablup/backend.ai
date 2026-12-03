package validate_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type part struct {
	Label string `json:"label" validate:"min=1,max=16"`
}

type input struct {
	Name  string  `json:"name" validate:"min=1,max=64"`
	Note  *string `json:"note,omitempty" validate:"omitnil,max=10"`
	Parts []*part `json:"parts,omitempty" validate:"omitnil,max=3,dive"`
	Owner *part   `json:"owner,omitempty"`
}

// scalars hold the Go types gqlgen and oapi-codegen use for scalars.
type scalars struct {
	ID   uuid.UUID `json:"id"`
	At   time.Time `json:"at"`
	Tags []string  `json:"tags"`
}

func fields(t *testing.T, err error) []validate.FieldError {
	t.Helper()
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

func fe(field, rule, param string) validate.FieldError {
	return validate.FieldError{Field: field, Rule: rule, Param: param}
}

func TestStructLengthBoundaries(t *testing.T) {
	v := validate.New()
	tests := []struct {
		name string
		in   string
		want []validate.FieldError
	}{
		{"length 0", "", []validate.FieldError{fe("name", "min", "1")}},
		{"length 1", "a", nil},
		{"length max", strings.Repeat("a", 64), nil},
		{"length max+1", strings.Repeat("a", 65), []validate.FieldError{fe("name", "max", "64")}},
		{"hangul max counts characters", strings.Repeat("가", 64), nil},
		{"hangul max+1", strings.Repeat("가", 65), []validate.FieldError{fe("name", "max", "64")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := v.Struct(&input{Name: tt.in})
			if tt.want == nil {
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if got := fields(t, err); !slices.Equal(got, tt.want) {
				t.Fatalf("fields = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStructAbsentAndEmpty(t *testing.T) {
	v := validate.New()
	empty := ""
	for name, in := range map[string]input{
		"optional fields absent":   {Name: "a"},
		"empty list":               {Name: "a", Parts: []*part{}},
		"null list element":        {Name: "a", Parts: []*part{nil}},
		"optional given empty":     {Name: "a", Note: &empty},
		"nested object is checked": {Name: "a", Owner: &part{Label: "ok"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := v.Struct(in); err != nil {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestStructPathsAndSeveralFailures(t *testing.T) {
	v := validate.New()
	long := "0123456789a"
	err := v.Struct(&input{
		Note:  &long,
		Parts: []*part{{Label: "ok"}, {Label: ""}, {Label: strings.Repeat("x", 17)}},
		Owner: &part{},
	})
	want := []validate.FieldError{
		fe("name", "min", "1"), fe("note", "max", "10"), fe("owner.label", "min", "1"),
		fe("parts[1].label", "min", "1"), fe("parts[2].label", "max", "16"),
	}
	got := fields(t, err)
	if len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Fatalf("fields = %v, missing %v", got, w)
		}
	}
}

func TestListPaths(t *testing.T) {
	v := validate.New()
	got := fields(t, v.List([]*part{{Label: "a"}, {Label: ""}}))
	if !slices.Equal(got, []validate.FieldError{fe("[1].label", "min", "1")}) {
		t.Fatalf("fields = %v", got)
	}
	if err := v.List([]*part(nil)); err != nil {
		t.Fatalf("a nil list: %v", err)
	}
}

func TestNoInputValueInTheError(t *testing.T) {
	v := validate.New()
	err := v.Struct(&input{Name: "hunter2-" + strings.Repeat("s", 70)})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error = %v", err)
	}
}

func TestNotAValidationFailureIsAnInternalError(t *testing.T) {
	v := validate.New()
	err := v.Struct((*input)(nil))
	if err == nil {
		t.Fatal("a nil pointer must not pass silently")
	}
	if _, ok := errcode.KindOf(err); ok {
		t.Fatalf("error %v has a kind, want a plain error", err)
	}
}

func TestScalarStructsPass(t *testing.T) {
	v := validate.New()
	in := scalars{ID: uuid.MustParse("0192a000-0000-7000-8000-000000000001"), At: time.Now(), Tags: []string{"a"}}
	if err := v.Struct(in); err != nil {
		t.Fatalf("Struct: %v", err)
	}
	if err := v.List([]time.Time{time.Now()}); err != nil {
		t.Fatalf("List of time: %v", err)
	}
}

// request has the shape of an oapi-codegen request object.
type request struct {
	ID   uuid.UUID
	Body *input
}

type streamRequest struct {
	Body io.Reader
}

type multipartRequest struct {
	Body *multipart.Reader
}

type listRequest struct {
	Body *[]part
}

// countingReader fails the test when it is read.
type countingReader struct {
	t *testing.T
}

func (r countingReader) Read([]byte) (int, error) {
	r.t.Error("the validator read the stream")
	return 0, io.EOF
}

func TestRequestObjects(t *testing.T) {
	v := validate.New()
	t.Run("body path has no type name or Body", func(t *testing.T) {
		got := fields(t, v.Struct(request{Body: &input{Owner: &part{}}}))
		if !slices.Contains(got, fe("name", "min", "1")) || !slices.Contains(got, fe("owner.label", "min", "1")) {
			t.Fatalf("fields = %v", got)
		}
	})
	t.Run("nil body", func(t *testing.T) {
		if err := v.Struct(request{}); err != nil {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("streams are not read", func(t *testing.T) {
		mr := multipart.NewReader(strings.NewReader(""), "b")
		for name, in := range map[string]any{
			"io.Reader":        streamRequest{Body: countingReader{t}},
			"bytes.Reader":     streamRequest{Body: bytes.NewReader([]byte("x"))},
			"nil reader":       streamRequest{},
			"multipart.Reader": multipartRequest{Body: mr},
		} {
			if err := v.Struct(in); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	})
	t.Run("a top-level list body is not followed", func(t *testing.T) {
		body := []part{{Label: ""}}
		if err := v.Struct(listRequest{Body: &body}); err != nil {
			t.Fatalf("error = %v: the list body unexpectedly failed, so it is followed now", err)
		}
	})
}

func TestMiddlewareRunsBeforeTheHandler(t *testing.T) {
	v := validate.New()
	reached := false
	next := func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) {
		reached = true
		return nil, nil
	}
	h := v.Middleware()(next, "op")
	if _, err := h(t.Context(), nil, nil, request{Body: &input{}}); err == nil || reached {
		t.Fatalf("err = %v, reached = %v", err, reached)
	}
	if _, err := h(t.Context(), nil, nil, request{Body: &input{Name: "a"}}); err != nil || !reached {
		t.Fatalf("err = %v, reached = %v", err, reached)
	}
}
