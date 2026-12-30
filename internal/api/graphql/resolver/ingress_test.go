package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

func TestIngressNodeAuth(t *testing.T) {
	if got := ingressNode(ingress.Ingress{}); got.AuthState != nil || got.AuthFailureReason != nil {
		t.Errorf("public: %v %v", got.AuthState, got.AuthFailureReason)
	}
	got := ingressNode(ingress.Ingress{Auth: &ingress.AuthStatus{State: ingress.AuthApplied}})
	if got.AuthState == nil || *got.AuthState != gen.IngressAuthStateApplied || got.AuthFailureReason != nil {
		t.Errorf("applied: %v %v", got.AuthState, got.AuthFailureReason)
	}
	got = ingressNode(ingress.Ingress{Auth: &ingress.AuthStatus{State: ingress.AuthFailed, Reason: "r"}})
	if got.AuthState == nil || !got.AuthState.IsValid() || got.AuthFailureReason == nil || *got.AuthFailureReason != "r" {
		t.Errorf("failed: %v %v", got.AuthState, got.AuthFailureReason)
	}
}
