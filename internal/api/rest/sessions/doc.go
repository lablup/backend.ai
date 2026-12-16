// Package sessionsrest is the REST side of the sessions tag. The OpenAPI source is
// api/openapi/sessions.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler answers
// not implemented for the compute schedule only.
package sessionsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag sessions --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
