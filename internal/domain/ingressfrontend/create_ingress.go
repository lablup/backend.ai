package ingressfrontend

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	maxTargetPort = 65535
	// maxNewFrontends is the most addresses one create of an ingress names.
	maxNewFrontends = 100
)

// FrontendPath is the field path of the frontend at index in the list of a new ingress.
func FrontendPath(index int) string {
	return fmt.Sprintf("frontends[%d]", index)
}

// ValidateCreateIngress checks the target port, the number of the frontends and that no group is
// named twice.
func ValidateCreateIngress(in CreateIngressInput) error {
	if p := in.TargetPort; p != nil && (*p < 1 || *p > maxTargetPort) {
		return invalidIngress("target_port", fmt.Sprintf("targetPort is 1 to %d", maxTargetPort))
	}
	return validateNewFrontends(in.Frontends)
}

// ValidateCreateSessionIngress checks the frontends of the ingress when they are given.
func ValidateCreateSessionIngress(in CreateSessionIngressInput) error {
	if in.Frontends == nil {
		return nil
	}
	return validateNewFrontends(in.Frontends)
}

// validateNewFrontends checks the number of the frontends and that no group is named twice.
func validateNewFrontends(frontends []CreateInput) error {
	if len(frontends) == 0 || len(frontends) > maxNewFrontends {
		return invalidIngress("frontends", fmt.Sprintf("name 1 to %d frontends", maxNewFrontends))
	}
	seen := make(map[ingressgatewaygroup.IngressGatewayGroupID]bool, len(frontends))
	for i, f := range frontends {
		if seen[f.GroupID] {
			return invalidIngress(FrontendPath(i)+".ingress_gateway_group_id", "an ingress gateway group is named twice")
		}
		seen[f.GroupID] = true
	}
	return nil
}

// invalidIngress is the invalid input of the field at path of a create of an ingress.
func invalidIngress(path, msg string) error {
	return errcode.NewEntity(ingress.Kind{}.Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg).
		Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
}
