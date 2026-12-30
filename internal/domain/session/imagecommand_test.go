package session_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestOnlyAnInteractiveSessionChoosesTheImageCommand(t *testing.T) {
	yes, no := true, false
	batch, inference := session.KindBatch, session.KindInference
	setting := &session.BatchInput{StartupCommand: "true"}
	for name, tc := range map[string]struct {
		in      session.CreateInput
		refused bool
	}{
		"left out is interactive": {in: session.CreateInput{RunsImageCommand: &yes}},
		"batch":                   {in: session.CreateInput{Kind: &batch, Batch: setting, RunsImageCommand: &yes}, refused: true},
		"batch, not chosen":       {in: session.CreateInput{Kind: &batch, Batch: setting, RunsImageCommand: &no}},
		"inference":               {in: session.CreateInput{Kind: &inference, RunsImageCommand: &yes}, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.in.Validate()
			if kind, _ := errcode.KindOf(err); (kind == errcode.InvalidInput) != tc.refused || (err != nil) != tc.refused {
				t.Errorf("Validate = %v, want refused %t", err, tc.refused)
			}
		})
	}
}
