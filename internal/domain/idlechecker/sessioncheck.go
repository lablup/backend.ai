package idlechecker

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Phase is the result of the last check of a session, as `session_idle_checks.last_status`
// stores it.
type Phase string

// The phases.
const (
	PhaseNotChecked   Phase = "not_checked"
	PhaseReadyToCheck Phase = "ready_to_check"
	PhaseActive       Phase = "active"
	PhaseIdle         Phase = "idle"
	PhaseIdleExpired  Phase = "idle_expired"
	PhaseExcluded     Phase = "excluded"
)

// SessionCheck is the result of one idle checker for one session.
type SessionCheck struct {
	SessionID           entity.SessionID
	IdleCheckerID       entity.IdleCheckerID
	LastStatus          Phase
	LastMessage         *string
	ExpireAt            *time.Time
	IsManual            bool
	ManuallyTriggeredBy *entity.UserID
	UpdatedAt           time.Time
}

// SessionPair names one checker and one session of an exclude or an include.
type SessionPair struct {
	SessionID     entity.SessionID
	IdleCheckerID entity.IdleCheckerID
}

// Targets are the entities the permission is asked of: the session.
func (p SessionPair) Targets() []entity.RuntimeID { return []entity.RuntimeID{p.SessionID.Runtime()} }

// ValidateSessionPairs checks the pairs of an exclude or an include: at least one, at most
// MaxBulkItems, each pair once.
func ValidateSessionPairs(op errcode.Operation, pairs []SessionPair) error {
	switch {
	case len(pairs) == 0:
		return invalid(op, "no pair is named")
	case len(pairs) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d pairs are named, over the limit %d", len(pairs), MaxBulkItems))
	}
	seen := make(map[SessionPair]struct{}, len(pairs))
	for _, p := range pairs {
		if _, ok := seen[p]; ok {
			return invalid(op, fmt.Sprintf("the pair of session %s and idle checker %s is named twice", p.SessionID, p.IdleCheckerID))
		}
		seen[p] = struct{}{}
	}
	return nil
}

// SessionCheckListInput is the input of the list of the checks under each of several
// sessions: the page and the skip apply to each session on its own. The order is the checker
// id.
type SessionCheckListInput struct {
	Sessions []entity.SessionID
	Page     query.Page
	Skip     query.Skip
}

// SessionCheckList is the checks of one session.
type SessionCheckList struct {
	SessionID entity.SessionID
	Page      query.Result[SessionCheck]
}

// SessionCheckLists is the answer of the list of the checks under several sessions.
type SessionCheckLists = query.Partial[entity.SessionID, SessionCheckList]
