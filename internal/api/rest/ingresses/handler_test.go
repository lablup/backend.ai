package ingressesrest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/ingress"
)

func TestResponseAuth(t *testing.T) {
	for _, tt := range []struct {
		auth *ingress.AuthStatus
		want []string
	}{
		{nil, []string{`"auth_state":null`, `"auth_failure_reason":null`}},
		{&ingress.AuthStatus{State: ingress.AuthApplied}, []string{`"auth_state":"applied"`, `"auth_failure_reason":null`}},
		{&ingress.AuthStatus{State: ingress.AuthFailed, Reason: "r"}, []string{`"auth_state":"failed"`, `"auth_failure_reason":"r"`}},
	} {
		body, err := json.Marshal(response(ingress.Ingress{Auth: tt.auth}))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tt.want {
			if !strings.Contains(string(body), want) {
				t.Errorf("%s not in %s", want, body)
			}
		}
	}
}
