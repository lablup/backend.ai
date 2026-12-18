package agent_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestCheckPurgeable(t *testing.T) {
	for _, tc := range []struct {
		status agent.Status
		ok     bool
	}{
		{agent.StatusAlive, false}, {agent.StatusRestarting, false}, {agent.StatusLost, true}, {agent.StatusTerminated, true},
	} {
		err := agent.CheckPurgeable(tc.status)
		if (err == nil) != tc.ok {
			t.Errorf("CheckPurgeable(%s) = %v, want ok=%v", tc.status, err, tc.ok)
		}
		if err != nil && !errors.Is(err, errcode.Conflict) {
			t.Errorf("CheckPurgeable(%s) = %v, want Conflict", tc.status, err)
		}
	}
}

func TestMoveInputRefusesReschedule(t *testing.T) {
	in := agent.MoveInput{Policy: agent.PolicyReschedule}
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Validate = %v, want InvalidInput", err)
	}
	in.Policy = agent.PolicyTerminate
	if err := in.Validate(); err != nil {
		t.Fatalf("Validate = %v", err)
	}
}

func TestMoveBlockedNamesTheSessions(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	err := agent.MoveBlocked([]uuid.UUID{id}, 1)
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("MoveBlocked = %v, want Conflict", err)
	}
	if got := err.Error(); !strings.Contains(got, id.String()) {
		t.Fatalf("message %q does not name the session %s", got, id)
	}
}

func TestUpdateInputNeedsAField(t *testing.T) {
	if err := (agent.UpdateInput{}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty update = %v, want InvalidInput", err)
	}
	on := true
	if err := (agent.UpdateInput{Schedulable: &on}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	if err := agent.ValidateBulkIDs(errcode.Update, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no ids = %v, want InvalidInput", err)
	}
	ids := make([]entity.AgentID, agent.MaxBulkItems+1)
	if err := agent.ValidateBulkIDs(errcode.Update, ids); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("too many ids = %v, want InvalidInput", err)
	}
}

func TestReportValidate(t *testing.T) {
	ok := agent.Report{Name: "a", ObservedAt: timeNow(), Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	lost := ok
	lost.Status = agent.StatusLost
	if err := lost.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a report of LOST = %v, want InvalidInput", err)
	}
	noName := ok
	noName.Name = " "
	if err := noName.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a report with no name = %v, want InvalidInput", err)
	}
	for name, shareable := range map[string]int32{"negative": -1, "over the count": 3} {
		bad := ok
		bad.Capacities = []agent.Capacity{{SlotName: "cuda.mem", Capacity: "1", Devices: &agent.Devices{Count: 2, Memory: "1", Shareable: shareable}}}
		if err := bad.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("shareable devices %s = %v, want InvalidInput", name, err)
		}
	}
}

func timeNow() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
