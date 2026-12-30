package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
)

func TestIngressGatewayNodeAuth(t *testing.T) {
	if got := ingressGatewayNode(ingressgateway.IngressGateway{}); got.AuthState != nil || got.AuthFailureReason != nil {
		t.Errorf("public: %v %v", got.AuthState, got.AuthFailureReason)
	}
	got := ingressGatewayNode(ingressgateway.IngressGateway{Auth: &ingressgateway.AuthStatus{State: ingressgateway.AuthApplied}})
	if got.AuthState == nil || *got.AuthState != gen.IngressGatewayAuthStateApplied || got.AuthFailureReason != nil {
		t.Errorf("applied: %v %v", got.AuthState, got.AuthFailureReason)
	}
	got = ingressGatewayNode(ingressgateway.IngressGateway{Auth: &ingressgateway.AuthStatus{State: ingressgateway.AuthFailed, Reason: "r"}})
	if got.AuthState == nil || !got.AuthState.IsValid() || got.AuthFailureReason == nil || *got.AuthFailureReason != "r" {
		t.Errorf("failed: %v %v", got.AuthState, got.AuthFailureReason)
	}
}
