package history

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Source is a table of the old scheduling histories, which are copied into transition_history.
type Source string

// The sources.
const (
	SourceSession      Source = "session_scheduling_history"
	SourceKernel       Source = "kernel_scheduling_history"
	SourceDeployment   Source = "deployment_history"
	SourceRoute        Source = "route_history"
	SourceReplicaGroup Source = "replica_group_history"
)

// Sources lists the sources in the order they are copied.
func Sources() []Source {
	return []Source{SourceSession, SourceKernel, SourceDeployment, SourceRoute, SourceReplicaGroup}
}

// Legacy is a row of an old table with the columns the tables share. Category is the
// handler_category or the category of the table that has one.
type Legacy struct {
	ID        uuid.UUID
	TargetID  uuid.UUID
	Category  string
	Phase     string
	From, To  *string
	Result    string
	ErrorCode *string
	Message   string
	SubSteps  []byte
	Attempts  int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Imported is a row of the old tables as a row of transition_history. The category is state
// and the actor is a worker.
type Imported struct {
	ID         uuid.UUID
	TargetType entity.Type
	TargetID   uuid.UUID
	From       *string
	To         string
	Phase      *string
	Result     Result
	ErrorCode  *string
	Message    *string
	Attempts   int32
	SubSteps   []byte
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// StartFailureCode is the error code of a replica that failed to start and has no code.
const StartFailureCode = "failed_to_start"

// maxStateLength is the size of the from_state and to_state columns.
const maxStateLength = 32

// importRule is what differs between the sources.
type importRule struct {
	target entity.Type
	// categories are the categories that are copied; nil copies every row.
	categories []string
	// rename maps a value of the old table to the value of v2, after lower case.
	rename map[string]string
	// states are the states v2 declares; nil takes every value.
	states map[string]bool
}

func stateSet(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// rule returns the rule of a source; the zero rule for an unknown one.
func (s Source) rule() importRule {
	switch s {
	case SourceSession:
		return importRule{
			target: "session",
			rename: map[string]string{"scheduled": "preparing", "pulling": "preparing", "prepared": "preparing", "deprioritizing": "pending", "rescheduling": "stopping"},
			states: stateSet("pending", "reserved", "preparing", "creating", "running", "stopping", "stopped", "terminating", "terminated", "cancelled"),
		}
	case SourceKernel:
		return importRule{
			target: "kernel",
			rename: map[string]string{"scheduled": "preparing", "pulling": "preparing"},
			states: stateSet("pending", "preparing", "prepared", "creating", "running", "terminating", "terminated", "cancelled"),
		}
	case SourceDeployment:
		return importRule{
			target:     "deployment",
			categories: []string{"lifecycle"},
			rename:     map[string]string{"destroying": "terminating", "destroyed": "terminated"},
			states:     stateSet("pending", "deploying", "rolling_back", "ready", "terminating", "terminated"),
		}
	case SourceRoute:
		// A health row keeps the health values, which the replica states do not list.
		return importRule{
			target:     "replica",
			categories: []string{"lifecycle", "health"},
			rename:     map[string]string{"provisioning": "creating", "failed_to_start": "terminated"},
		}
	case SourceReplicaGroup:
		return importRule{
			target:     "replica_group",
			categories: []string{"lifecycle"},
			rename:     map[string]string{"rolling": "deploying", "stable": "ready", "draining": "terminating", "drained": "terminated"},
			states:     stateSet("deploying", "ready", "terminating", "terminated"),
		}
	}
	return importRule{}
}

func replicaStates() map[string]bool {
	return stateSet("creating", "running", "terminating", "terminated")
}

// results maps the result of the old tables. A result not listed (skipped) has no
// counterpart.
func importResult(old string) (Result, bool) {
	switch strings.ToLower(old) {
	case "success":
		return ResultSuccess, true
	case "failure", "need_retry", "expired", "give_up":
		return ResultFailure, true
	}
	return "", false
}

// Convert turns a row of the source into a row of transition_history. It reports false for a
// row that is not copied: another category, no attempt (skipped), a value v2 does not
// declare, a success that changes nothing, a health row that changes nothing, and a row with
// no to state and no from state. A failure with no to state keeps the from state.
func (s Source) Convert(l Legacy) (Imported, bool) {
	r := s.rule()
	if r.target == "" || (r.categories != nil && !containsFold(r.categories, l.Category)) {
		return Imported{}, false
	}
	result, ok := importResult(l.Result)
	if !ok {
		return Imported{}, false
	}
	from, to := convertState(r, l.From), convertState(r, l.To)
	failedToStart := s == SourceRoute && (isState(l.To, "failed_to_start"))
	if failedToStart {
		result = ResultFailure
	}
	switch {
	case to == nil && from == nil:
		return Imported{}, false
	case to == nil && result == ResultFailure:
		to = from
	case to == nil:
		return Imported{}, false
	}
	if !declared(s, r, l.Category, from) || !declared(s, r, l.Category, to) {
		return Imported{}, false
	}
	if from != nil && *from == *to && (result == ResultSuccess || strings.EqualFold(l.Category, "health")) {
		return Imported{}, false
	}
	out := Imported{
		ID: l.ID, TargetType: r.target, TargetID: l.TargetID, From: from, To: *to,
		Phase: nonEmpty(l.Phase), Result: result, ErrorCode: l.ErrorCode, Message: nonEmpty(l.Message),
		Attempts: max(l.Attempts, 1), SubSteps: l.SubSteps, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
	if failedToStart && out.ErrorCode == nil {
		code := StartFailureCode
		out.ErrorCode = &code
	}
	return out, true
}

// declared tells whether v is a state v2 declares for the source; an absent value and a
// health value are.
func declared(s Source, r importRule, category string, v *string) bool {
	switch {
	case v == nil || len(*v) > maxStateLength:
		return v == nil
	case s == SourceRoute && strings.EqualFold(category, "health"):
		return true
	case s == SourceRoute:
		return replicaStates()[*v]
	}
	return r.states[*v]
}

func convertState(r importRule, v *string) *string {
	if v == nil || *v == "" {
		return nil
	}
	n := strings.ToLower(*v)
	if renamed, ok := r.rename[n]; ok {
		n = renamed
	}
	return &n
}

func isState(v *string, want string) bool { return v != nil && strings.EqualFold(*v, want) }

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ReadRequest is what a read of a source asks: rows not older than Since, after the position
// After, at most Batch of them.
type ReadRequest struct {
	Since time.Time
	After ImportPosition
	Batch int
}

// ImportPosition is where the copy of a source stopped: the row last copied, in the order
// created_at DESC, id DESC, so the copy goes from the newest row to the oldest. The zero
// CreatedAt is a copy that has not started.
type ImportPosition struct {
	CreatedAt time.Time
	ID        uuid.UUID
	// Skipped counts the rows left out so far.
	Skipped int64
	// Completed is set when the source has no row left in the period.
	Completed bool
}
