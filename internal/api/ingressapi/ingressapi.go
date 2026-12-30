// Package ingressapi holds the operations of the ingress the REST handler and the GraphQL
// resolver call.
package ingressapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the ingress the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingress.CreateInput, ingress.Ingress]
	capability.Getter[ingressid.IngressID, ingress.Ingress]
	Update(ctx context.Context, id ingressid.IngressID, in ingress.UpdateInput) (ingress.Ingress, error)
	Purge(ctx context.Context, id ingressid.IngressID) (ingress.Ingress, error)
	GlobalSearch(ctx context.Context, in ingress.SearchInput) (query.Result[ingress.Ingress], error)
	SearchOfGroup(ctx context.Context, id ingressgroupid.IngressGroupID, in ingress.SearchInput) (query.Result[ingress.Ingress], error)
	SearchOfExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingress.SearchInput) (query.Result[ingress.Ingress], error)
	ListUnderGroup(ctx context.Context, id ingressgroupid.IngressGroupID, in ingress.SearchInput) (query.Result[ingress.Ingress], error)
	ListUnderExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingress.SearchInput) (query.Result[ingress.Ingress], error)
}

// InvalidFilter is the invalid input of a filter or an order the searches cannot apply.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(ingress.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
