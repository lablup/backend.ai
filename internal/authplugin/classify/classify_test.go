package classify_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
)

func TestClassifyTellsTheContractErrorsThroughWrapping(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want classify.Class
	}{
		"invalid credentials": {authplugin.ErrInvalidCredentials, classify.ClassInvalidCredentials},
		"wrapped":             {fmt.Errorf("ldap bind: %w", authplugin.ErrInvalidCredentials), classify.ClassInvalidCredentials},
		"unavailable":         {authplugin.ErrUnavailable, classify.ClassUnavailable},
		"revoked":             {authplugin.ErrRevoked, classify.ClassRevoked},
		"undecided":           {fmt.Errorf("refresh: %w", authplugin.ErrUndecided), classify.ClassUndecided},
		"rejected":            {&authplugin.Rejected{Reason: "blocked"}, classify.ClassRejected},
		"input required":      {fmt.Errorf("step: %w", &authplugin.InputRequired{Fields: []authplugin.Field{{Name: "code"}}}), classify.ClassInputRequired},
		"other":               {errors.New("boom"), classify.ClassOther},
		"nil":                 {nil, classify.ClassOther},
	} {
		if got := classify.Classify(tc.err); got != tc.want {
			t.Errorf("%s: class = %s, want %s", name, got, tc.want)
		}
	}
}
