package notificationdispatch

import (
	"bytes"
	"fmt"
	"text/template"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// RuleType is the kind of event a notification rule reports.
type RuleType string

// The rule types.
const (
	RuleSessionStarted            RuleType = "session.started"
	RuleSessionTerminated         RuleType = "session.terminated"
	RuleArtifactDownloadCompleted RuleType = "artifact.download.completed"
	RuleDeploymentStateChanged    RuleType = "deployment.state.changed"
)

// Selector picks the transition_history rows of one rule type: the rows of TargetType whose
// state changed (`from_state <> to_state`, category `state`) and, when FromStates or ToStates
// is not empty, whose old or new state is one of them. A row is a success unless
// IncludeFailure is set, which also picks the rows whose result is a failure: the state
// moved because the work failed.
type Selector struct {
	TargetType     string
	FromStates     []string
	ToStates       []string
	IncludeFailure bool
}

// The target type and the states of an artifact revision whose import ends: a revision that
// was pulling or verifying becomes available, needs approval or failed.
const targetArtifactRevision = "artifact_revision"

// Selector returns the rows the rule type picks. It returns false for a rule type the worker
// does not send yet.
func (t RuleType) Selector() (Selector, bool) {
	switch t {
	case RuleSessionStarted:
		return Selector{TargetType: "session", ToStates: []string{"running"}}, true
	case RuleSessionTerminated:
		return Selector{TargetType: "session", ToStates: []string{"terminated"}}, true
	case RuleDeploymentStateChanged:
		return Selector{TargetType: "deployment"}, true
	case RuleArtifactDownloadCompleted:
		return Selector{
			TargetType: targetArtifactRevision, FromStates: []string{"pulling", "verifying"},
			ToStates: []string{"available", "needs_approval", "failed"}, IncludeFailure: true,
		}, true
	}
	return Selector{}, false
}

// Sendable lists the rule types the worker sends.
func Sendable() []RuleType {
	return []RuleType{RuleSessionStarted, RuleSessionTerminated, RuleArtifactDownloadCompleted, RuleDeploymentStateChanged}
}

// Status is the result of a delivery.
type Status string

// The statuses of a delivery.
const (
	StatusPending   Status = "pending"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// Channel is where a delivery goes. Secret is the decrypted `secret` of the channel, a JSON
// object, and is empty when the channel has none.
type Channel struct {
	Type     string
	Settings entityext.Settings
	Secret   string
}

// Ref names one delivery: the rule and the history row it reports.
type Ref struct {
	Rule    entity.NotificationRuleID
	History uuid.UUID
}

// Backoff is how often and how long a failed delivery is tried again: MaxAttempts attempts,
// Base after the first and twice as long after each next one, at most Max.
type Backoff struct {
	MaxAttempts int
	Base        time.Duration
	Max         time.Duration
}

// Due is a pending delivery whose time has come.
type Due struct {
	RuleID           entity.NotificationRuleID
	HistoryID        uuid.UUID
	HistoryCreatedAt time.Time
	RuleType         RuleType
	Template         string
	Attempts         int
	Channel          Channel
	// Data are the values a template reads as `.Data`.
	Data map[string]string
	// Fault is not empty when the delivery cannot be built (the secret does not decrypt).
	Fault string
}

// Message is a rendered notification.
type Message struct {
	HistoryID uuid.UUID
	Channel   Channel
	Body      string
}

// Vars are the values a message template reads.
type Vars struct {
	RuleType  string
	Timestamp string
	Data      map[string]string
}

// Renderer makes the text of a message from a template and its values. The template syntax is
// the one of the implementation.
type Renderer interface {
	Render(template string, vars Vars) (string, error)
}

// NewRenderer returns the Renderer the worker uses.
func NewRenderer() Renderer { return textRenderer{} }

// textRenderer renders with text/template; a value Vars does not have is an error.
type textRenderer struct{}

func (textRenderer) Render(src string, vars Vars) (string, error) {
	t, err := template.New("message").Option("missingkey=error").Parse(src)
	if err != nil {
		return "", fmt.Errorf("parse the message template: %w", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, vars); err != nil {
		return "", fmt.Errorf("render the message: %w", err)
	}
	return buf.String(), nil
}

// Ref returns the reference of the delivery.
func (d Due) Ref() Ref { return Ref{Rule: d.RuleID, History: d.HistoryID} }

// Render makes the message of d with r, stamped with the time of its history row. A template that does not parse or that names a value Data does
// not have is an error.
func (d Due) Render(r Renderer) (Message, error) {
	vars := Vars{RuleType: string(d.RuleType), Timestamp: d.HistoryCreatedAt.UTC().Format(time.RFC3339), Data: d.Data}
	body, err := r.Render(d.Template, vars)
	if err != nil {
		return Message{}, err
	}
	return Message{HistoryID: d.HistoryID, Channel: d.Channel, Body: body}, nil
}

// Retry says when a delivery that failed for the attempts-th time is tried again: Base times
// two for each earlier attempt, at most Max, after now. It returns false when attempts
// reaches MaxAttempts: the delivery is failed.
func Retry(attempts int, now time.Time, b Backoff) (time.Time, bool) {
	if attempts >= b.MaxAttempts {
		return time.Time{}, false
	}
	wait := b.Base
	for range attempts - 1 {
		wait *= 2
		if wait >= b.Max {
			wait = b.Max
			break
		}
	}
	return now.Add(min(wait, b.Max)), true
}
