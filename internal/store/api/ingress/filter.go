package ingressstore

import (
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingress.Filter] {
	return search.FilterSpec[ingress.Filter]{
		Fields: []search.Field[ingress.Filter]{
			search.UUIDField(schema.IngressesIngressGroupID, func(f ingress.Filter) *query.UUIDFilter { return f.IngressGroupID }),
			search.UUIDField(schema.IngressesExecutionEnvironmentID, func(f ingress.Filter) *query.UUIDFilter { return f.ExecutionEnvironmentID }),
			search.NullableStringField(schema.IngressesGatewayName, func(f ingress.Filter) *query.StringFilter { return f.GatewayName }),
			search.TimeField(schema.IngressesCreatedAt, func(f ingress.Filter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingress.Filter) search.Nested[ingress.Filter] {
			return search.Nested[ingress.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}
