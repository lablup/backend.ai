package login_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/login"
)

func TestPickUserPrefersTheExactMatchAndRefusesTwoEmailsInAnotherCase(t *testing.T) {
	a := login.Facts{Email: "a"}
	b := login.Facts{Email: "b"}
	for _, tc := range []struct {
		name       string
		candidates []login.Candidate
		want       string
		ok         bool
	}{
		{"none", nil, "", false},
		{"one in lower case", []login.Candidate{{Facts: a}}, "a", true},
		{"two in lower case are ambiguous", []login.Candidate{{Facts: a}, {Facts: b}}, "", false},
		{"the exact email wins", []login.Candidate{{Facts: a}, {Facts: b, ExactEmail: true}}, "b", true},
		{"the exact username wins over the lower case", []login.Candidate{{Facts: a}, {Facts: b, ExactUsername: true}}, "b", true},
		{"the exact email wins over the exact username", []login.Candidate{{Facts: a, ExactUsername: true}, {Facts: b, ExactEmail: true}}, "b", true},
	} {
		got, ok := login.PickUser(tc.candidates)
		if ok != tc.ok || got.Email != tc.want {
			t.Errorf("%s: %q, %v; want %q, %v", tc.name, got.Email, ok, tc.want, tc.ok)
		}
	}
}
