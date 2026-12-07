package lifecycle_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

func TestMove(t *testing.T) {
	const (
		ready   = lifecycle.DesiredReady
		deleted = lifecycle.DesiredDeleted
		purged  = lifecycle.DesiredPurged
	)
	cases := []struct {
		name    string
		cur, to lifecycle.DesiredState
		code    string
		msg     string
	}{
		{"ready to ready", ready, ready, "", ""},
		{"ready to deleted", ready, deleted, "", ""},
		{"ready to purged", ready, purged, "domain_purge_conflict", "purge needs a soft deleted domain; the domain is ready"},
		{"deleted to ready", deleted, ready, "", ""},
		{"deleted to deleted", deleted, deleted, "", ""},
		{"deleted to purged", deleted, purged, "", ""},
		{"purged to ready", purged, ready, "domain_restore_conflict", "the domain is purged and cannot be restored"},
		{"purged to deleted", purged, deleted, "domain_soft-delete_conflict", "the domain is purged"},
		{"purged to purged", purged, purged, "", ""},
	}
	l := lifecycle.New("domain")
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := l.Move(c.cur, c.to)
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var e *errcode.Error
			if !errors.As(err, &e) || e.Code() != c.code || e.Msg != c.msg {
				t.Fatalf("err = %v, want code %s msg %q", err, c.code, c.msg)
			}
		})
	}
}

func TestMoveUnknownState(t *testing.T) {
	l := lifecycle.New("domain")
	for _, c := range []struct{ cur, to lifecycle.DesiredState }{
		{"gone", lifecycle.DesiredReady},
		{lifecycle.DesiredReady, "gone"},
	} {
		var e *errcode.Error
		if err := l.Move(c.cur, c.to); !errors.As(err, &e) || e.Kind != errcode.Internal {
			t.Errorf("Move(%s, %s) = %v, want an internal error", c.cur, c.to, err)
		}
	}
}

func TestEntityNameInMessage(t *testing.T) {
	err := lifecycle.New("resource_group").Move(lifecycle.DesiredReady, lifecycle.DesiredPurged)
	var e *errcode.Error
	if !errors.As(err, &e) || e.Msg != "purge needs a soft deleted resource group; the resource group is ready" {
		t.Fatalf("err = %v", err)
	}
}
