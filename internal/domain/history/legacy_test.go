package history_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/history"
)

func str(s string) *string { return &s }

func legacy(category string, from, to *string, result string) history.Legacy {
	return history.Legacy{
		ID: uuid.Must(uuid.NewV7()), TargetID: uuid.Must(uuid.NewV7()), Category: category, Phase: "check",
		From: from, To: to, Result: result, Message: "m", Attempts: 2, CreatedAt: time.Unix(100, 0), UpdatedAt: time.Unix(200, 0),
	}
}

func TestConvertMapsTheValues(t *testing.T) {
	cases := []struct {
		name     string
		source   history.Source
		in       history.Legacy
		from, to string
		result   history.Result
	}{
		{"session pulling", history.SourceSession, legacy("", str("PENDING"), str("PULLING"), "SUCCESS"), "pending", "preparing", history.ResultSuccess},
		{"session rescheduling", history.SourceSession, legacy("", str("running"), str("rescheduling"), "success"), "running", "stopping", history.ResultSuccess},
		{"session deprioritizing", history.SourceSession, legacy("", nil, str("deprioritizing"), "success"), "", "pending", history.ResultSuccess},
		{"kernel scheduled", history.SourceKernel, legacy("", str("pending"), str("scheduled"), "success"), "pending", "preparing", history.ResultSuccess},
		{"deployment destroyed", history.SourceDeployment, legacy("lifecycle", str("destroying"), str("destroyed"), "success"), "terminating", "terminated", history.ResultSuccess},
		{"group stable", history.SourceReplicaGroup, legacy("lifecycle", str("rolling"), str("stable"), "success"), "deploying", "ready", history.ResultSuccess},
		{"group drained", history.SourceReplicaGroup, legacy("lifecycle", str("draining"), str("drained"), "success"), "terminating", "terminated", history.ResultSuccess},
		{"replica provisioning", history.SourceRoute, legacy("lifecycle", nil, str("provisioning"), "success"), "", "creating", history.ResultSuccess},
		{"replica health", history.SourceRoute, legacy("health", str("healthy"), str("unhealthy"), "success"), "healthy", "unhealthy", history.ResultSuccess},
		{"need_retry is a failure", history.SourceSession, legacy("", str("pending"), str("pending"), "need_retry"), "pending", "pending", history.ResultFailure},
		{"give_up is a failure", history.SourceKernel, legacy("", str("pending"), str("preparing"), "give_up"), "pending", "preparing", history.ResultFailure},
		{"expired is a failure", history.SourceKernel, legacy("", str("pending"), nil, "expired"), "pending", "pending", history.ResultFailure},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := c.source.Convert(c.in)
			if !ok {
				t.Fatal("the row is skipped")
			}
			from := ""
			if got.From != nil {
				from = *got.From
			}
			if from != c.from || got.To != c.to || got.Result != c.result {
				t.Errorf("from %q, to %q, result %q; want %q, %q, %q", from, got.To, got.Result, c.from, c.to, c.result)
			}
			if got.ID != c.in.ID || got.TargetID != c.in.TargetID || got.Attempts != 2 || !got.CreatedAt.Equal(c.in.CreatedAt) || !got.UpdatedAt.Equal(c.in.UpdatedAt) {
				t.Errorf("the identity and the times do not carry over: %+v", got)
			}
		})
	}
}

func TestConvertKeepsTheTargetOfTheSource(t *testing.T) {
	want := map[history.Source]string{
		history.SourceSession: "session", history.SourceKernel: "kernel", history.SourceDeployment: "deployment",
		history.SourceRoute: "replica", history.SourceReplicaGroup: "replica_group",
	}
	in := map[history.Source]history.Legacy{
		history.SourceSession:      legacy("", nil, str("pending"), "success"),
		history.SourceKernel:       legacy("", nil, str("pending"), "success"),
		history.SourceDeployment:   legacy("lifecycle", nil, str("pending"), "success"),
		history.SourceRoute:        legacy("lifecycle", nil, str("creating"), "success"),
		history.SourceReplicaGroup: legacy("lifecycle", nil, str("deploying"), "success"),
	}
	for _, s := range history.Sources() {
		got, ok := s.Convert(in[s])
		if !ok || string(got.TargetType) != want[s] {
			t.Errorf("%s: target = %q, converted = %v; want %q", s, got.TargetType, ok, want[s])
		}
	}
}

func TestConvertSkipsWhatIsNotCopied(t *testing.T) {
	cases := []struct {
		name   string
		source history.Source
		in     history.Legacy
	}{
		{"a deployment sync row", history.SourceDeployment, legacy("sync", str("ready"), str("deploying"), "success")},
		{"a deployment scaling row", history.SourceDeployment, legacy("scaling", str("ready"), str("deploying"), "success")},
		{"a replica group scaling row", history.SourceReplicaGroup, legacy("scaling", str("rolling"), str("stable"), "success")},
		{"a replica row of another category", history.SourceRoute, legacy("scaling", str("creating"), str("running"), "success")},
		{"a row with no attempt", history.SourceSession, legacy("", str("pending"), str("reserved"), "skipped")},
		{"a state v2 does not declare", history.SourceSession, legacy("", str("pending"), str("error"), "success")},
		{"a preempted state", history.SourceSession, legacy("", str("running"), str("preempted"), "success")},
		{"a scaling state", history.SourceDeployment, legacy("lifecycle", str("ready"), str("scaling"), "success")},
		{"a success that changes nothing", history.SourceSession, legacy("", str("scheduled"), str("pulling"), "success")},
		{"a health row that changes nothing", history.SourceRoute, legacy("health", str("healthy"), str("healthy"), "failure")},
		{"no to state and no from state", history.SourceKernel, legacy("", nil, nil, "failure")},
		{"no to state of a success", history.SourceKernel, legacy("", str("pending"), nil, "success")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, ok := c.source.Convert(c.in); ok {
				t.Errorf("the row is copied: %+v", got)
			}
		})
	}
}

func TestConvertFailureToStartIsATerminatedReplica(t *testing.T) {
	got, ok := history.SourceRoute.Convert(legacy("lifecycle", str("provisioning"), str("failed_to_start"), "success"))
	if !ok || got.To != "terminated" || got.Result != history.ResultFailure || got.ErrorCode == nil || *got.ErrorCode != history.StartFailureCode {
		t.Fatalf("got %+v, %v", got, ok)
	}
	in := legacy("lifecycle", str("provisioning"), str("failed_to_start"), "failure")
	in.ErrorCode = str("E1")
	got, _ = history.SourceRoute.Convert(in)
	if got.ErrorCode == nil || *got.ErrorCode != "E1" {
		t.Errorf("the error code of the row is replaced: %+v", got.ErrorCode)
	}
}

func TestConvertAFailureWithNoToStateKeepsTheState(t *testing.T) {
	got, ok := history.SourceSession.Convert(legacy("", str("pulling"), nil, "failure"))
	if !ok || got.From == nil || *got.From != "preparing" || got.To != "preparing" || got.Result != history.ResultFailure {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestConvertRaisesAttemptsToOne(t *testing.T) {
	in := legacy("", nil, str("pending"), "success")
	in.Attempts = 0
	if got, ok := history.SourceSession.Convert(in); !ok || got.Attempts != 1 {
		t.Errorf("attempts = %d, %v", got.Attempts, ok)
	}
}
