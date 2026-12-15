// Package retentionpoliciesrest is the REST side of the retention-policies tag. The OpenAPI source is
// api/openapi/retention-policies.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package retentionpoliciesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag retention-policies --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
