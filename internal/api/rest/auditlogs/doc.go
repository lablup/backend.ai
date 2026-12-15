// Package auditlogsrest is the REST side of the audit-logs tag. The OpenAPI source is
// api/openapi/audit-logs.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements
// the searches and the aggregate; the scopes of a record answer 501.
package auditlogsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag audit-logs --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
