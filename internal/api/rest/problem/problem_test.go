package problem_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestStatus(t *testing.T) {
	cases := map[errcode.Kind]int{
		errcode.InvalidInput:    http.StatusBadRequest,
		errcode.Unauthorized:    http.StatusUnauthorized,
		errcode.Forbidden:       http.StatusForbidden,
		errcode.NotFound:        http.StatusNotFound,
		errcode.Conflict:        http.StatusConflict,
		errcode.NotImplemented:  http.StatusNotImplemented,
		errcode.TooManyRequests: http.StatusTooManyRequests,
		errcode.BadGateway:      http.StatusBadGateway,
		errcode.Unavailable:     http.StatusServiceUnavailable,
		errcode.Internal:        http.StatusInternalServerError,
		errcode.Kind("other"):   http.StatusInternalServerError,
	}
	for k, want := range cases {
		if got := problem.Status(k); got != want {
			t.Errorf("Status(%s) = %d, want %d", k, got, want)
		}
	}
}

func TestOf(t *testing.T) {
	notFound := errcode.NewEntity("domain", errcode.Read, errcode.NotFound).WithMsg("no such domain")
	internal := errcode.NewEntity("domain", errcode.Update, errcode.Internal).WithMsg("secret detail")
	cases := []struct {
		name   string
		err    error
		status int
		code   string
		msg    string
	}{
		{"4xx shows msg", notFound, 404, "domain_read_not-found", "no such domain"},
		{"wrapped errcode", fmt.Errorf("load: %w", notFound), 404, "domain_read_not-found", "no such domain"},
		{"5xx hides msg", internal, 500, "domain_update_internal", ""},
		{"plain error is internal", errors.New("boom"), 500, "server_handle_internal", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := problem.Of(c.err)
			if status != c.status || body.ErrorCode != c.code || body.Msg != c.msg {
				t.Fatalf("Of = %d %+v", status, body)
			}
			if body.Type != problem.TypePrefix+c.code || body.Title != http.StatusText(c.status) {
				t.Fatalf("type and title = %q, %q", body.Type, body.Title)
			}
		})
	}
}
