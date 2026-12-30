package session_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestHoldsAppValue(t *testing.T) {
	for name, tc := range map[string]struct {
		text, value string
		want        bool
	}{
		"as it is":                      {text: "bad heap", value: "heap", want: true},
		"under 4 bytes":                 {text: "bad abc", value: "abc"},
		"short, across the words":       {text: "the app did not start", value: "heap"},
		"7 bytes split":                 {text: "secr et1", value: "secret1"},
		"8 bytes split":                 {text: "secr\net\t12", value: "secret12", want: true},
		"a value with spaces, joined":   {text: "passphrase here", value: "pass phrase", want: true},
		"split by a format character":   {text: "environ-sec\u202eret", value: "environ-secret", want: true},
		"another text":                  {text: "no port", value: "environ-secret"},
		"4 bytes with spaces, as it is": {text: "a b c d", value: "b c ", want: true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := session.HoldsAppValue(tc.text, tc.value); got != tc.want {
				t.Errorf("HoldsAppValue(%q, %q) = %v, want %v", tc.text, tc.value, got, tc.want)
			}
		})
	}
}
