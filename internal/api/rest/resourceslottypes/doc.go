// Package resourceslottypesrest is the REST side of the resource-slot-types tag. The OpenAPI source is
// api/openapi/resource-slot-types.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the routes
// of the tag; the handlers convert the request and call resourceslottypeapi.Ops.
package resourceslottypesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag resource-slot-types --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
