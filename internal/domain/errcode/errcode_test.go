package errcode_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestCode(t *testing.T) {
	cases := []struct {
		name string
		err  *errcode.Error
		want string
	}{
		{"entity", errcode.NewEntity(entity.DomainKind{}.Type(), errcode.Read, errcode.NotFound), "domain_read_not-found"},
		{"entity with underscore", errcode.NewEntity("resource_group", errcode.SoftDelete, errcode.Conflict), "resource-group_soft-delete_conflict"},
		{"field", errcode.NewField("user", "ssh_key", errcode.Update, errcode.Forbidden), "user-ssh-key_update_forbidden"},
		{"system", errcode.NewSystem("db", errcode.Search, errcode.Internal), "db_search_internal"},
		{"invalid input", errcode.NewEntity("user", errcode.Create, errcode.InvalidInput), "user_create_bad-request"},
		{"unauthorized", errcode.NewEntity("user", errcode.Read, errcode.Unauthorized), "user_read_unauthorized"},
		{"not implemented", errcode.NewEntity("user", errcode.Purge, errcode.NotImplemented), "user_purge_not-implemented"},
	}
	for _, c := range cases {
		if got := c.err.Code(); got != c.want {
			t.Errorf("%s: code = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestIsKind(t *testing.T) {
	err := fmt.Errorf("load: %w", errcode.NewEntity("domain", errcode.Read, errcode.NotFound))
	if !errors.Is(err, errcode.NotFound) {
		t.Fatal("expected NotFound")
	}
	for _, k := range []errcode.Kind{errcode.Conflict, errcode.Forbidden, errcode.InvalidInput, errcode.NotImplemented, errcode.TooManyRequests, errcode.Unauthorized, errcode.BadGateway, errcode.Unavailable, errcode.Internal} {
		if errors.Is(err, k) {
			t.Errorf("must not match %s", k)
		}
	}
	if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Fatalf("KindOf = %q, %v", k, ok)
	}
	if _, ok := errcode.KindOf(errors.New("plain")); ok {
		t.Fatal("a plain error has no kind")
	}
}

func TestIsSameCode(t *testing.T) {
	err := errcode.NewEntity("domain", errcode.Read, errcode.NotFound).WithMsg("no such domain")
	if !errors.Is(err, errcode.NewEntity("domain", errcode.Read, errcode.NotFound)) {
		t.Fatal("same code must match")
	}
	if errors.Is(err, errcode.NewEntity("user", errcode.Read, errcode.NotFound)) {
		t.Fatal("another domain must not match")
	}
}

func TestAsAndWrap(t *testing.T) {
	cause := errors.New("no rows")
	base := errcode.NewEntity("domain", errcode.Read, errcode.NotFound)
	err := fmt.Errorf("get: %w", base.WithMsg("no such domain").Wrap(cause))

	var e *errcode.Error
	if !errors.As(err, &e) {
		t.Fatal("expected *Error")
	}
	if e.Msg != "no such domain" || e.Domain != "domain" || e.Operation != errcode.Read {
		t.Fatalf("e = %+v", e)
	}
	if !errors.Is(err, cause) {
		t.Fatal("cause must stay reachable")
	}
	if base.Msg != "" || base.Err != nil {
		t.Fatal("WithMsg and Wrap must not change the receiver")
	}
	if got := e.Error(); got != "domain_read_not-found: no such domain: no rows" {
		t.Fatalf("Error() = %q", got)
	}
}

func TestIsRejection(t *testing.T) {
	for _, tc := range []struct {
		kind errcode.Kind
		want bool
	}{
		{errcode.InvalidInput, true}, {errcode.NotFound, true}, {errcode.Conflict, true},
		{errcode.Internal, false}, {errcode.Forbidden, false},
	} {
		if got := errcode.IsRejection(errcode.NewEntity("user", errcode.Create, tc.kind)); got != tc.want {
			t.Errorf("IsRejection(%s) = %v, want %v", tc.kind, got, tc.want)
		}
	}
	if errcode.IsRejection(errors.New("plain")) {
		t.Error("an error that is not an Error is not a rejection")
	}
	if !errcode.IsConflict(errcode.NewEntity("user", errcode.Create, errcode.Conflict)) || errcode.IsConflict(errors.New("plain")) {
		t.Error("IsConflict does not match the kind Conflict alone")
	}
}

func TestIsDenial(t *testing.T) {
	for _, k := range []errcode.Kind{errcode.Unauthorized, errcode.Forbidden, errcode.NotFound, errcode.Internal} {
		err := fmt.Errorf("write: %w", errcode.NewSystem("login", errcode.Update, k))
		want := k == errcode.Unauthorized || k == errcode.Forbidden
		if got := errcode.IsDenial(err); got != want {
			t.Errorf("IsDenial(%s) = %v, want %v", k, got, want)
		}
	}
	if errcode.IsDenial(errors.New("plain")) {
		t.Error("a plain error is no denial")
	}
}
