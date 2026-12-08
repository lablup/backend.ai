// Package domainsrest is the REST side of the domains tag. The OpenAPI source is
// api/openapi/domains.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it converts the generated types
// to the types of internal/domain/domain and calls a domainapi.Ops, which the domain store
// implements. An error that Ops returns is answered as a problem response; an item of a
// partial bulk operation that failed is in `failed`.
package domainsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag domains --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
