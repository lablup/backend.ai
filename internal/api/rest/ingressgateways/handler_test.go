package ingressgatewaysrest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
)

func TestResponseAuth(t *testing.T) {
	for _, tt := range []struct {
		auth *ingressgateway.AuthStatus
		want []string
	}{
		{nil, []string{`"auth_state":null`, `"auth_failure_reason":null`}},
		{&ingressgateway.AuthStatus{State: ingressgateway.AuthApplied}, []string{`"auth_state":"applied"`, `"auth_failure_reason":null`}},
		{&ingressgateway.AuthStatus{State: ingressgateway.AuthFailed, Reason: "r"}, []string{`"auth_state":"failed"`, `"auth_failure_reason":"r"`}},
	} {
		body, err := json.Marshal(response(ingressgateway.IngressGateway{Auth: tt.auth}))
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
