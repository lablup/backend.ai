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
	if entityext.Name(in.Kind) != KindKubernetes {
		return nil
	}
	if !c.Kubernetes {
		return invalid(errcode.Create, "a kubernetes ingress needs a kubernetes execution environment")
	}
	if in.Gateway.Namespace != c.Namespace {
		return invalid(errcode.Create, "the Gateway namespace is not the namespace of the execution environment")
	}
	return nil
}

// MissingCluster is the invalid input of an execution environment that does not exist.
func MissingCluster() error {
	return invalid(errcode.Create, "the execution environment does not exist")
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
