package pageinput_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func ptr[T any](v T) *T { return &v }

func TestPage(t *testing.T) {
	cases := []struct {
		name   string
		args   pageinput.Args
		limit  int
		offset int
	}{
		{"no arguments gives the default limit", pageinput.Args{}, query.DefaultLimit, 0},
		{"limit and offset", pageinput.Args{Limit: ptr(5), Offset: ptr(2)}, 5, 2},
		{"offset only", pageinput.Args{Offset: ptr(7)}, query.DefaultLimit, 7},
		{"zero limit", pageinput.Args{Limit: ptr(0)}, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := c.args.Page()
			if err != nil {
				t.Fatal(err)
			}
			if p.EffectiveLimit() != c.limit || p.EffectiveOffset() != c.offset {
				t.Fatalf("limit=%d offset=%d, want %d %d", p.EffectiveLimit(), p.EffectiveOffset(), c.limit, c.offset)
			}
		})
	}
}

func TestPageErrors(t *testing.T) {
	cases := []struct {
		name string
		args pageinput.Args
	}{
		{"negative limit", pageinput.Args{Limit: ptr(-1)}},
		{"negative offset", pageinput.Args{Offset: ptr(-1)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.args.Page()
			if !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("err = %v, want InvalidInput", err)
			}
			if !errors.Is(err, query.ErrPageNegative) {
				t.Fatalf("err = %v, want it to wrap %v", err, query.ErrPageNegative)
			}
			var e *errcode.Error
			if !errors.As(err, &e) || e.Code() != "pagination_search_bad-request" {
				t.Fatalf("code = %v", err)
			}
		})
	}
}
