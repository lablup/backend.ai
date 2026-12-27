// Package devicemodelsrest is the REST side of the device-models tag. The OpenAPI source is
// api/openapi/device-models.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the routes
// of the tag; the handlers convert the request and call devicemodelapi.Ops.
package devicemodelsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag device-models --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
