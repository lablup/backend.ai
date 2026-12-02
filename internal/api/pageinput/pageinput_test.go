package pageinput_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func ptr[T any](v T) *T { return &v }

func TestPage(t *testing.T) {
	cursor := query.EncodeCursor(uuid.MustParse("0192a1b2-0000-7000-8000-000000000003"))
	cases := []struct {
		name string
		args pageinput.Args
		mode query.PageMode
	}{
		{"no arguments", pageinput.Args{}, query.ModeOffset},
		{"offset form", pageinput.Args{Limit: ptr(5), Offset: ptr(2)}, query.ModeOffset},
		{"cursor form", pageinput.Args{First: ptr(5), After: &cursor}, query.ModeCursor},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := c.args.Page()
			if err != nil {
				t.Fatal(err)
			}
			if p.Mode() != c.mode {
				t.Fatalf("mode = %v, want %v", p.Mode(), c.mode)
			}
		})
	}
}

func TestPageErrors(t *testing.T) {
	bad := "not-a-cursor"
	cases := []struct {
		name string
		args pageinput.Args
		want error
	}{
		{"mixed forms", pageinput.Args{Limit: ptr(5), First: ptr(5)}, query.ErrPageMixed},
		{"negative", pageinput.Args{Limit: ptr(-1)}, query.ErrPageNegative},
		{"first with last", pageinput.Args{First: ptr(1), Last: ptr(1)}, query.ErrPageDirection},
		{"bad after", pageinput.Args{After: &bad}, query.ErrCursorInvalid},
		{"bad before", pageinput.Args{Before: &bad}, query.ErrCursorInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.args.Page()
			if !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("err = %v, want InvalidInput", err)
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want it to wrap %v", err, c.want)
			}
			var e *errcode.Error
			if !errors.As(err, &e) || e.Code() != "pagination_search_bad-request" {
				t.Fatalf("code = %v", err)
			}
		})
	}
}
