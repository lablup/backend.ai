// Package runtimevariantsrest is the REST side of the runtime-variants tag. The OpenAPI source is
// api/openapi/runtime-variants.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler converts the
// generated types to the domain types of internal/domain/runtimevariant and calls the
// operations of internal/api/runtimevariantapi.
package runtimevariantsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag runtime-variants --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
