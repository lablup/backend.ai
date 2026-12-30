package ingress

import (
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxBulkItems is the number of items a bulk get takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create.
type CreateInput struct {
	IngressGroupID         ingressgroup.IngressGroupID
	ExecutionEnvironmentID entity.ExecutionEnvironmentID
	// Kind is the name of the entity extension that runs the ingress.
	Kind string
	// Settings are the settings of the kind, a JSON object. Left out, `{}`.
	Settings json.RawMessage
	// Gateway is required for a KindKubernetes ingress and refused for another kind.
	Gateway *Gateway
}

// Validate checks the values that need no other row. The kind and the settings are checked by
// the registry, and the execution environment by CheckCluster.
func (in CreateInput) Validate() error {
	if entityext.Name(in.Kind) != KindKubernetes {
		if in.Gateway != nil {
			return invalid(errcode.Create, fmt.Sprintf("an ingress of the kind %q takes no Gateway", in.Kind))
		}
		return nil
	}
	if in.Gateway == nil {
		return invalid(errcode.Create, "a kubernetes ingress needs a Gateway")
	}
	return in.Gateway.Validate(errcode.Create)
}

// UpdateInput is the input of an update. A nil field stays. The ingress group and the execution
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
// kind of the ingress, the registry the kind and the settings, and CheckCluster the execution
// environment.
func (in UpdateInput) Validate() error {
	if in.Gateway != nil {
		return in.Gateway.Validate(errcode.Update)
	}
	return nil
}

// CheckGateway returns the Gateway of an ingress of kind that had cur. A kind other than
// KindKubernetes has none: it takes no Gateway and drops the one it had.
func (in UpdateInput) CheckGateway(kind entityext.Name, cur *Gateway) (*Gateway, error) {
	if kind != KindKubernetes {
		if in.Gateway != nil {
			return nil, invalid(errcode.Update, fmt.Sprintf("an ingress of the kind %q takes no Gateway", kind))
		}
		return nil, nil
	}
	if in.Gateway != nil {
		return in.Gateway, nil
	}
	if cur == nil {
		return nil, invalid(errcode.Update, "a kubernetes ingress needs a Gateway")
	}
	return cur, nil
}

// UpdateItem is one ingress of an update and its input.
type UpdateItem struct {
	ID    ingress.IngressID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() ingress.IngressID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Cluster is what the rules of an ingress read of its execution environment.
type Cluster struct {
	// Kubernetes is true for an execution environment of the Kubernetes runtime.
	Kubernetes bool
	// Namespace is the namespace of the kernels, empty for none.
	Namespace string
}

// CheckCluster refuses a KindKubernetes ingress on an execution environment that is not of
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
		return invalid(op, "a kubernetes ingress needs a kubernetes execution environment")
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

// FrontendsLeft is the conflict of a purge of an ingress while an ingress frontend of its group
// runs in its execution environment.
func FrontendsLeft() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("an ingress frontend still has an address through the ingress")
}

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, and each
// ingress once.
func ValidateBulkIDs(op errcode.Operation, ids []ingress.IngressID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no ingress is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d ingresses are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ingress.IngressID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("ingress %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
