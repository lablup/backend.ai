package workersession_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// A kernel observed failed is observed only while it is terminating, so the reports of the
// preparation and the creation do not replace the reason of a rejected request.
func TestAFailedKernelIsObservedOnlyWhileTerminating(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	for _, tc := range []struct {
		state session.KernelState
		want  bool
	}{
		{session.KernelPreparing, false},
		{session.KernelCreating, false},
		{session.KernelRunning, false},
		{session.KernelTerminating, true},
	} {
		id, kernel := e.AddSession(e.GroupA, string(tc.state))
		setKernelState(e, kernel, string(tc.state))
		e.Observe(kernel, "failed", `{}`)
		got, err := s.ObserveCandidates(t.Context(), session.ObserveScan{Scan: session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10}, State: tc.state})
		if err != nil {
			t.Fatal(err)
		}
		if has := slices.Contains(got, entity.NewFieldID[entity.KernelKind](kernel)); has != tc.want {
			t.Errorf("%s (session %s): candidate = %v, want %v", tc.state, id, has, tc.want)
		}
	}
}
