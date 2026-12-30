package ingressgatewaystore

import (
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingressgateway.Filter] {
	return search.FilterSpec[ingressgateway.Filter]{
		Fields: []search.Field[ingressgateway.Filter]{
			search.UUIDField(schema.IngressGatewaysIngressGatewayGroupID, func(f ingressgateway.Filter) *query.UUIDFilter { return f.IngressGatewayGroupID }),
			search.UUIDField(schema.IngressGatewaysExecutionEnvironmentID, func(f ingressgateway.Filter) *query.UUIDFilter { return f.ExecutionEnvironmentID }),
			search.NullableStringField(schema.IngressGatewaysGatewayName, func(f ingressgateway.Filter) *query.StringFilter { return f.GatewayName }),
			search.TimeField(schema.IngressGatewaysCreatedAt, func(f ingressgateway.Filter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingressgateway.Filter) search.Nested[ingressgateway.Filter] {
			return search.Nested[ingressgateway.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}
