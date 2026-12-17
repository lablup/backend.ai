// Package executionenvironmentsrest is the REST side of the execution-environments tag. The
// OpenAPI source is api/openapi/execution-environments.yaml; go generate bundles it with the
// shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package executionenvironmentsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag execution-environments --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
