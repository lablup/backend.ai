package authplugin_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
)

func TestClassifyTellsTheContractErrorsThroughWrapping(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want authplugin.Class
	}{
		"invalid credentials": {authplugin.ErrInvalidCredentials, authplugin.ClassInvalidCredentials},
		"wrapped":             {fmt.Errorf("ldap bind: %w", authplugin.ErrInvalidCredentials), authplugin.ClassInvalidCredentials},
		"unavailable":         {authplugin.ErrUnavailable, authplugin.ClassUnavailable},
		"revoked":             {authplugin.ErrRevoked, authplugin.ClassRevoked},
		"undecided":           {fmt.Errorf("refresh: %w", authplugin.ErrUndecided), authplugin.ClassUndecided},
		"rejected":            {&authplugin.Rejected{Reason: "blocked"}, authplugin.ClassRejected},
		"input required":      {fmt.Errorf("step: %w", &authplugin.InputRequired{Fields: []authplugin.Field{{Name: "code"}}}), authplugin.ClassInputRequired},
		"other":               {errors.New("boom"), authplugin.ClassOther},
		"nil":                 {nil, authplugin.ClassOther},
	} {
		if got := authplugin.Classify(tc.err); got != tc.want {
			t.Errorf("%s: class = %s, want %s", name, got, tc.want)
		}
	}
}

func TestRejectedKeepsItsCause(t *testing.T) {
	cause := errors.New("account locked")
	err := &authplugin.Rejected{Reason: "blocked", Err: cause}
	if !errors.Is(err, cause) {
		t.Error("Rejected does not unwrap to its cause")
	}
	if got := err.Error(); !strings.Contains(got, "blocked") || !strings.Contains(got, "account locked") {
		t.Errorf("Error() = %q, want the reason and the cause", got)
	}
}

func TestACredentialAndAnAssertionHideTheirSecrets(t *testing.T) {
	cred := authplugin.Credential{Username: "alice", Password: "s3cret-pw"}
	a := authplugin.Assertion{Issuer: "i", Subject: "s", RefreshToken: "s3cret-token", IDToken: "s3cret-id"}
	s := authplugin.Session{Issuer: "i", Subject: "s", RefreshToken: "s3cret-token", IDToken: "s3cret-id"}
	for name, got := range map[string]string{
		"credential String":   cred.String(),
		"credential GoString": fmt.Sprintf("%#v", cred),
		"credential %v":       fmt.Sprintf("%v", cred),
		"credential log":      cred.LogValue().String(),
		"assertion %+v":       fmt.Sprintf("%+v", a),
		"assertion %#v":       fmt.Sprintf("%#v", a),
		"assertion log":       a.LogValue().String(),
		"session %+v":         fmt.Sprintf("%+v", s),
		"session log":         s.LogValue().String(),
	} {
		if strings.Contains(got, "s3cret") {
			t.Errorf("%s shows a secret: %s", name, got)
		}
	}
	var _ slog.LogValuer = cred
}

func TestAnAssertionNamesAnAccount(t *testing.T) {
	if err := (authplugin.Assertion{Subject: "s"}).Validate(); err == nil {
		t.Error("an assertion with no issuer is valid")
	}
	if err := (authplugin.Assertion{Issuer: "i"}).Validate(); err == nil {
		t.Error("an assertion with no subject is valid")
	}
	if err := (authplugin.Assertion{Issuer: "i", Subject: "s"}).Validate(); err != nil {
		t.Errorf("a complete assertion is invalid: %v", err)
	}
}

func TestARedirectIsAnAddressOrAForm(t *testing.T) {
	form := &authplugin.PostForm{Action: "https://idp.example/sso"}
	for name, tc := range map[string]struct {
		r  authplugin.Redirect
		ok bool
	}{
		"address":        {authplugin.Redirect{URL: "https://idp.example/authorize"}, true},
		"form":           {authplugin.Redirect{PostForm: form}, true},
		"both":           {authplugin.Redirect{URL: "https://idp.example/", PostForm: form}, false},
		"neither":        {authplugin.Redirect{}, false},
		"form no action": {authplugin.Redirect{PostForm: &authplugin.PostForm{}}, false},
	} {
		if err := tc.r.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: Validate = %v, want ok %v", name, err, tc.ok)
		}
	}
}
