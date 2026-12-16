package notificationdispatch_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
)

func TestSelector(t *testing.T) {
	tests := []struct {
		rule notificationdispatch.RuleType
		want notificationdispatch.Selector
		ok   bool
	}{
		{notificationdispatch.RuleSessionStarted, notificationdispatch.Selector{TargetType: "session", ToStates: []string{"running"}}, true},
		{notificationdispatch.RuleSessionTerminated, notificationdispatch.Selector{TargetType: "session", ToStates: []string{"terminated"}}, true},
		{notificationdispatch.RuleDeploymentStateChanged, notificationdispatch.Selector{TargetType: "deployment"}, true},
		{notificationdispatch.RuleArtifactDownloadCompleted, notificationdispatch.Selector{
			TargetType: "artifact_revision", FromStates: []string{"pulling", "verifying"},
			ToStates: []string{"available", "needs_approval", "failed"}, IncludeFailure: true,
		}, true},
		{"unknown", notificationdispatch.Selector{}, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.rule), func(t *testing.T) {
			got, ok := tt.rule.Selector()
			if !reflect.DeepEqual(got, tt.want) || ok != tt.ok {
				t.Errorf("Selector() = %+v, %v, want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestSendableHaveASelector(t *testing.T) {
	for _, r := range notificationdispatch.Sendable() {
		if _, ok := r.Selector(); !ok {
			t.Errorf("%s is sendable and has no selector", r)
		}
	}
}

func TestRender(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	d := notificationdispatch.Due{
		HistoryID: uuid.Must(uuid.NewV7()), HistoryCreatedAt: at, RuleType: notificationdispatch.RuleSessionTerminated,
		Template: "{{ .RuleType }} {{ .Data.session_name }} at {{ .Timestamp }}",
		Data:     map[string]string{"session_name": "train"},
	}
	m, err := d.Render(notificationdispatch.NewRenderer())
	if err != nil {
		t.Fatal(err)
	}
	if want := "session.terminated train at 2026-01-02T03:04:05Z"; m.Body != want {
		t.Errorf("Body = %q, want %q", m.Body, want)
	}
	if m.HistoryID != d.HistoryID {
		t.Errorf("HistoryID = %s, want %s", m.HistoryID, d.HistoryID)
	}
}

func TestRenderErrors(t *testing.T) {
	for name, tpl := range map[string]string{
		"syntax":           "{{ .Data.session_name ",
		"unknown value":    "{{ .Data.nope }}",
		"unknown variable": "{{ .Nope }}",
	} {
		t.Run(name, func(t *testing.T) {
			d := notificationdispatch.Due{Template: tpl, Data: map[string]string{"session_name": "x"}}
			if _, err := d.Render(notificationdispatch.NewRenderer()); err == nil || strings.TrimSpace(err.Error()) == "" {
				t.Errorf("Render() error = %v, want an error", err)
			}
		})
	}
}

func TestRetry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	base, maximum := 30*time.Second, 5*time.Minute
	tests := []struct {
		attempts int
		want     time.Duration
		again    bool
	}{
		{1, 30 * time.Second, true},
		{2, time.Minute, true},
		{4, 4 * time.Minute, true},
		{5, 0, false},
		{9, 0, false},
	}
	for _, tt := range tests {
		got, again := notificationdispatch.Retry(tt.attempts, now, notificationdispatch.Backoff{MaxAttempts: 5, Base: base, Max: maximum})
		if again != tt.again || (again && !got.Equal(now.Add(tt.want))) {
			t.Errorf("Retry(%d) = %v, %v, want +%s, %v", tt.attempts, got, again, tt.want, tt.again)
		}
	}
	if got, _ := notificationdispatch.Retry(4, now, notificationdispatch.Backoff{MaxAttempts: 10, Base: base, Max: time.Minute}); !got.Equal(now.Add(time.Minute)) {
		t.Errorf("Retry past the maximum = %v, want +1m", got)
	}
}
