package session_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestABatchSessionNeedsACommand(t *testing.T) {
	batch := session.KindBatch
	of := func(command string) session.CreateInput {
		return session.CreateInput{Kind: &batch, Batch: &session.BatchInput{StartupCommand: command}}
	}
	for name, tc := range map[string]struct {
		in      session.CreateInput
		refused bool
	}{
		"empty":       {in: of(""), refused: true},
		"blank":       {in: of(" \t\n"), refused: true},
		"a command":   {in: of(" true\n")},
		"interactive": {in: session.CreateInput{}},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.in.Validate()
			if kind, _ := errcode.KindOf(err); (kind == errcode.InvalidInput) != tc.refused || (err != nil) != tc.refused {
				t.Errorf("Validate = %v, want refused %t", err, tc.refused)
			}
		})
	}
}
