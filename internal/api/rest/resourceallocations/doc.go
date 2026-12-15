// Package resourceallocationsrest is the REST side of the resource-allocations tag. The OpenAPI source is
// api/openapi/resource-allocations.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler
// answers not implemented until a store reads the rows of the tag.
package resourceallocationsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag resource-allocations --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
