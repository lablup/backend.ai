package deployment

import (
	"fmt"

	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxFrontends is the number of ingress frontends a create of a deployment asks for at most.
const MaxFrontends = 100

// FrontendInput is an ingress frontend a create of a deployment asks for.
type FrontendInput struct {
	GroupID ingressgatewaygroupentity.IngressGatewayGroupID
	// TargetPort is the port of the deployment that takes the requests.
	TargetPort int
	// Subdomain is the name. Nil assigns the id of the frontend without `-`.
	Subdomain *string
	// Port is the port of the address. Nil is 443.
	Port *int
	// Enforcement is strict when empty.
	Enforcement PortEnforcement
}

// PortEnforcement is what a create does when another frontend holds the port asked for.
type PortEnforcement string

// The enforcements.
const (
	// PortStrict refuses the create.
	PortStrict PortEnforcement = "strict"
	// PortPreferred takes a free port of the pool.
	PortPreferred PortEnforcement = "preferred"
)

// FrontendPath is the field path of the item at index of the ingress frontends of a create, in
// the snake case of the fields the stores answer.
func FrontendPath(index int) string {
	return fmt.Sprintf("ingress_frontends[%d]", index)
}

// ComponentPath is the field path prefix of the component at index of the components of a
// create of a deployment group.
func ComponentPath(index int) string {
	return fmt.Sprintf("components[%d].", index)
}

// AddedComponentPath is the field path prefix of the component of an add to a deployment group.
const AddedComponentPath = "component."

// targetPortRange is the refusal of a target port out of range, empty for a port in range.
func targetPortRange(port int) string {
	if port >= 1 && port <= maxPortNumber {
		return ""
	}
	return fmt.Sprintf("targetPort is 1 to %d", maxPortNumber)
}

// validateFrontends checks the number of the frontends and their target ports.
func validateFrontends(frontends []FrontendInput) error {
	if len(frontends) > MaxFrontends {
		return invalid(errcode.Create, fmt.Sprintf("ingressFrontends takes at most %d frontends", MaxFrontends))
	}
	for i, f := range frontends {
		if msg := targetPortRange(f.TargetPort); msg != "" {
			path := FrontendPath(i) + ".target_port"
			return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg).
				Wrap(entityext.FieldErrors{{Path: path, Rule: "range", Msg: msg}})
		}
	}
	return nil
}
