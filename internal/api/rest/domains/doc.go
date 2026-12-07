// Package domainsrest is the REST side of the domains tag. The OpenAPI source is
// api/openapi/domains.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler and Mount
// come with the implementation of the tag.
package domainsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag domains --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
