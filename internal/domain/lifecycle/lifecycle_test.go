package lifecycle_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

func TestConflicts(t *testing.T) {
	c := lifecycle.New("resource_group")
	cases := []struct {
		name string
		err  error
		code string
		msg  string
	}{
		{"update", c.Update(), "resource-group_update_conflict", "the resource group is deleted"},
		{"soft delete", c.SoftDelete(), "resource-group_soft-delete_conflict", "the resource group is purged"},
		{"restore", c.Restore(), "resource-group_restore_conflict", "the resource group is purged and cannot be restored"},
		{"purge", c.Purge(), "resource-group_purge_conflict", "purge needs a soft deleted resource group"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e *errcode.Error
			if !errors.As(tc.err, &e) || e.Code() != tc.code || e.Kind != errcode.Conflict || e.Msg != tc.msg {
				t.Fatalf("err = %v, want code %s and msg %q", tc.err, tc.code, tc.msg)
			}
		})
	}
}

func TestTransitionsDeclareThePurge(t *testing.T) {
	got := lifecycle.Transitions()
	if len(got) != 2 {
		t.Fatalf("transitions = %d, want 2", len(got))
	}
	begin, purge := got[0], got[1]
	if begin.From != lifecycle.StateDeleted || begin.Desired != lifecycle.DesiredPurged || begin.To != lifecycle.StatePurging || begin.Removes {
		t.Fatalf("begin_purge = %+v", begin)
	}
	if purge.From != lifecycle.StatePurging || purge.Desired != lifecycle.DesiredPurged || !purge.Removes {
		t.Fatalf("purge = %+v", purge)
	}
}

func TestOwnedTransitionsStartThePurgeOfAReadyChild(t *testing.T) {
	got := lifecycle.OwnedTransitions()
	if len(got) != 3 {
		t.Fatalf("transitions = %d, want 3", len(got))
	}
	owned := got[0]
	if owned.Phase != "begin_purge" || owned.From != lifecycle.StateReady || owned.Desired != lifecycle.DesiredPurged ||
		owned.To != lifecycle.StatePurging || owned.Removes {
		t.Fatalf("begin_purge_owned = %+v", owned)
	}
	for i, want := range lifecycle.Transitions() {
		if got[i+1] != want {
			t.Errorf("transition %d = %+v, want %+v", i+1, got[i+1], want)
		}
	}
}

func TestReadyPurgeTransitionsStartThePurgeOfAReadyRow(t *testing.T) {
	got := lifecycle.ReadyPurgeTransitions()
	if len(got) != 2 {
		t.Fatalf("transitions = %d, want 2", len(got))
	}
	begin, purge := got[0], got[1]
	if begin.Phase != "begin_purge" || begin.From != lifecycle.StateReady || begin.Desired != lifecycle.DesiredPurged ||
		begin.To != lifecycle.StatePurging || begin.Removes {
		t.Fatalf("begin_purge = %+v", begin)
	}
	if purge != lifecycle.Transitions()[1] {
		t.Fatalf("purge = %+v, want %+v", purge, lifecycle.Transitions()[1])
	}
}
