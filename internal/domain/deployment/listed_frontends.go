package deployment

import (
	"errors"
	"slices"

	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ListedFrontends is the list of ingress frontends a preset or a recipe gives a deployment.
type ListedFrontends struct {
	Items []ComponentFrontend
	// RoutePort is the port the request chooses; nil is none.
	RoutePort *int32
	// Serving are the ports of the revisions of the deployment.
	Serving []RevisionPorts
	// Allowed refuses a group the domain and the project do not both allow.
	Allowed func(ingressgatewaygroupentity.IngressGatewayGroupID) error
	// Path is the field of the request a refusal names.
	Path string
}

// Settle returns the frontends the deployment is made with and refuses a group not allowed, a
// port of an item that is not an HTTP port of the revision, two items on one port and group and,
// with no route port, an item with no port beside one with the number of the first port, in any
// group. An item with no port is on the route port, and is left out when that port, or the first
// one, is not HTTP. The result is not nil.
func (l ListedFrontends) Settle() ([]ComponentFrontend, error) {
	out := []ComponentFrontend{}
	type address struct {
		port  int32
		group ingressgatewaygroupentity.IngressGatewayGroupID
	}
	seen := map[address]bool{}
	for _, f := range l.Items {
		if err := l.Allowed(f.GroupID); err != nil {
			return nil, err
		}
		if f.TargetPort != nil {
			if err := CheckFrontendPort(errcode.Create, *f.TargetPort, l.Serving); err != nil {
				return nil, errors.Join(err, entityext.FieldErrors{{Path: l.Path, Rule: "invalid", Msg: "not an HTTP port of the revision"}})
			}
		} else if slices.ContainsFunc(l.Serving, func(p RevisionPorts) bool { return !p.Addressable(l.RoutePort) }) {
			continue
		} else if l.RoutePort != nil {
			f.TargetPort = l.RoutePort
		}
		at := address{port: firstPort(l.Serving), group: f.GroupID}
		if f.TargetPort != nil {
			at.port = *f.TargetPort
		}
		if seen[at] {
			return nil, l.refuse("the list names a port and an ingress gateway group more than once for the ports of the revision")
		}
		seen[at] = true
		out = append(out, f)
	}
	// The two would make two ingresses of the first port.
	first := firstPort(l.Serving)
	unnamed := func(f ComponentFrontend) bool { return f.TargetPort == nil }
	numbered := func(f ComponentFrontend) bool { return f.TargetPort != nil && *f.TargetPort == first }
	if slices.ContainsFunc(out, unnamed) && slices.ContainsFunc(out, numbered) {
		return nil, l.refuse("the list names the first port of the revision both with no target port and with its number")
	}
	return out, nil
}

// refuse is the refusal of the list as a whole.
func (l ListedFrontends) refuse(msg string) error {
	return errcode.NewField(Type(), "ingress_frontend", errcode.Create, errcode.InvalidInput).WithMsg(msg).
		Wrap(entityext.FieldErrors{{Path: l.Path, Rule: "invalid", Msg: msg}})
}

// firstPort is the first port of the revision, and 0 when it is not known.
func firstPort(serving []RevisionPorts) int32 {
	for _, r := range serving {
		if p, _ := r.RoutePort(nil); p != nil {
			return p.Port
		}
	}
	return 0
}
