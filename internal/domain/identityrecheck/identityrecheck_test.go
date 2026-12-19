package identityrecheck_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/identityrecheck"
)

func TestDecide(t *testing.T) {
	const limit = identityrecheck.DefaultUnavailableLimit
	tests := []struct {
		name        string
		answer      identityrecheck.Answer
		unavailable int
		want        identityrecheck.Action
	}{
		{"active", identityrecheck.AnswerActive, 2, identityrecheck.ActionConfirm},
		{"revoked", identityrecheck.AnswerRevoked, 0, identityrecheck.ActionRevoke},
		{"first unavailable", identityrecheck.AnswerUnavailable, 0, identityrecheck.ActionCount},
		{"second unavailable", identityrecheck.AnswerUnavailable, 1, identityrecheck.ActionCount},
		{"third unavailable", identityrecheck.AnswerUnavailable, 2, identityrecheck.ActionRevoke},
		{"undecided", identityrecheck.AnswerUndecided, 2, identityrecheck.ActionNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := identityrecheck.Decide(tt.answer, tt.unavailable, limit); got != tt.want {
				t.Errorf("Decide = %v, want %v", got, tt.want)
			}
		})
	}
}
