// Package sessionmetricsrest is the REST side of the session-metrics tag. The OpenAPI source is
// api/openapi/session-metrics.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the
// scoped query and the query over the whole system.
package sessionmetricsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag session-metrics --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
