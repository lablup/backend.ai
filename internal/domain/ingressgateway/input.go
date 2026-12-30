package ingressgateway

import (
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxBulkItems is the number of items a bulk get takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create.
type CreateInput struct {
	IngressGatewayGroupID  ingressgatewaygroup.IngressGatewayGroupID
	ExecutionEnvironmentID entity.ExecutionEnvironmentID
	// Kind is the name of the entity extension that runs the ingress gateway.
	Kind string
	// Settings are the settings of the kind, a JSON object. Left out, `{}`.
	Settings json.RawMessage
	// Gateway is required for a KindKubernetes ingress gateway and refused for another kind.
	Gateway *Gateway
}

// Validate checks the values that need no other row. The kind and the settings are checked by
// the registry, and the execution environment by CheckCluster.
func (in CreateInput) Validate() error {
	if entityext.Name(in.Kind) != KindKubernetes {
		if in.Gateway != nil {
			return invalid(errcode.Create, fmt.Sprintf("an ingress gateway of the kind %q takes no Gateway", in.Kind))
		}
		return nil
	}
	if in.Gateway == nil {
		return invalid(errcode.Create, "a kubernetes ingress gateway needs a Gateway")
	}
	return in.Gateway.Validate(errcode.Create)
}

// UpdateInput is the input of an update. A nil field stays. The ingress gateway group and the execution
// environment are not changed.
type UpdateInput struct {
	Kind *string
	// Settings replace the settings. Left out they stay, and are `{}` for a new kind.
	Settings json.RawMessage
	Gateway  *Gateway
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Kind == nil && in.Settings == nil && in.Gateway == nil
}

// Validate checks the values that need no other row. CheckGateway checks the Gateway with the
// kind of the ingress gateway, the registry the kind and the settings, and CheckCluster the execution
// environment.
func (in UpdateInput) Validate() error {
	if in.Gateway != nil {
		return in.Gateway.Validate(errcode.Update)
	}
	return nil
}

// CheckGateway returns the Gateway of an ingress gateway of kind that had cur. A kind other than
// KindKubernetes has none: it takes no Gateway and drops the one it had.
func (in UpdateInput) CheckGateway(kind entityext.Name, cur *Gateway) (*Gateway, error) {
	if kind != KindKubernetes {
		if in.Gateway != nil {
			return nil, invalid(errcode.Update, fmt.Sprintf("an ingress gateway of the kind %q takes no Gateway", kind))
		}
		return nil, nil
	}
	if in.Gateway != nil {
		return in.Gateway, nil
	}
	if cur == nil {
		return nil, invalid(errcode.Update, "a kubernetes ingress gateway needs a Gateway")
	}
	return cur, nil
}

// UpdateItem is one ingress gateway of an update and its input.
type UpdateItem struct {
	ID    ingressgateway.IngressGatewayID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() ingressgateway.IngressGatewayID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Cluster is what the rules of an ingress gateway read of its execution environment.
type Cluster struct {
	// Kubernetes is true for an execution environment of the Kubernetes runtime.
	Kubernetes bool
	// Namespace is the namespace of the kernels, empty for none.
	Namespace string
}

// CheckCluster refuses a KindKubernetes ingress gateway on an execution environment that is not of
// Kubernetes, and a Gateway outside its namespace: the worker has permission only there. It
// takes an input Validate passed.
func (in CreateInput) CheckCluster(c Cluster) error {
	return c.Check(errcode.Create, entityext.Name(in.Kind), in.Gateway)
}

// Check is CheckCluster for the kind and the Gateway of a write, op.
func (c Cluster) Check(op errcode.Operation, kind entityext.Name, g *Gateway) error {
	if kind != KindKubernetes {
		return nil
	}
	if !c.Kubernetes {
		return invalid(op, "a kubernetes ingress gateway needs a kubernetes execution environment")
	}
	if g.Namespace != c.Namespace {
		return invalid(op, "the Gateway namespace is not the namespace of the execution environment")
	}
	return nil
}

// MissingCluster is the invalid input of an execution environment that does not exist.
func MissingCluster() error {
	return invalid(errcode.Create, "the execution environment does not exist")
}

// FrontendsLeft is the conflict of a purge of an ingress gateway while an ingress frontend of its group
// runs in its execution environment.
func FrontendsLeft() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("an ingress frontend still has an address through the ingress gateway")
}

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, and each
// ingress gateway once.
func ValidateBulkIDs(op errcode.Operation, ids []ingressgateway.IngressGatewayID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no ingress gateway is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d ingress gateways are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ingressgateway.IngressGatewayID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("ingress gateway %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
