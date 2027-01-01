// Package sessionlogsrest is the REST side of the session-logs tag. The OpenAPI source is
// api/openapi/session-logs.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the
// cursor search of one scope and that of the whole system.
package sessionlogsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag session-logs --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
