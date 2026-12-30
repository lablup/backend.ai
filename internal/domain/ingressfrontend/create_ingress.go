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
	invalid := func(path, msg string) error {
		return errcode.NewEntity(ingress.Kind{}.Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
	}
	if p := in.TargetPort; p != nil && (*p < 1 || *p > maxTargetPort) {
		return invalid("target_port", fmt.Sprintf("targetPort is 1 to %d", maxTargetPort))
	}
	if len(in.Frontends) == 0 || len(in.Frontends) > maxNewFrontends {
		return invalid("frontends", fmt.Sprintf("name 1 to %d frontends", maxNewFrontends))
	}
	seen := make(map[ingressgatewaygroup.IngressGatewayGroupID]bool, len(in.Frontends))
	for i, f := range in.Frontends {
		if seen[f.GroupID] {
			return invalid(FrontendPath(i)+".ingress_gateway_group_id", "an ingress gateway group is named twice")
		}
		seen[f.GroupID] = true
	}
	return nil
}
