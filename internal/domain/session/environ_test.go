package session_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// A session request keeps the narrow rule of the environment variable names, and the session of a
// replica takes the names a kernel takes.
func TestCreateEnvironNamesOfARequestAndOfAReplica(t *testing.T) {
	cases := []struct {
		name             string
		request, replica bool
	}{
		{"A_1", true, true},
		{"a.b", false, true},
		{"my-var", false, true},
		{"1a", false, false},
		{"..x", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		in := session.CreateInput{KernelGroup: session.KernelGroupInput{Environ: []session.EnvironInput{{Key: c.name}}}}
		if err := in.Validate(); (err == nil) != c.request {
			t.Errorf("Validate(%q) = %v, want taken %v", c.name, err, c.request)
		} else if err != nil && !strings.Contains(err.Error(), "is not an environment variable name") {
			t.Errorf("Validate(%q) = %v, want the message of the name", c.name, err)
		}
		if err := in.ValidateReplica(); (err == nil) != c.replica {
			t.Errorf("ValidateReplica(%q) = %v, want taken %v", c.name, err, c.replica)
		}
	}
}
