// Package appconfigdefinitionsrest is the REST side of the app-config-definitions tag. The OpenAPI source is
// api/openapi/app-config-definitions.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it converts the generated types
// to the types of internal/domain/appconfig and calls an appconfigapi.DefinitionOps. An error
// that the Ops returns is answered as a problem response; an item of a partial bulk operation
// that failed is in `failed`.
package appconfigdefinitionsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag app-config-definitions --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
