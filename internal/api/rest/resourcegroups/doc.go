// Package resourcegroupsrest is the REST side of the resource-groups tag. The OpenAPI source is
// api/openapi/resource-groups.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the routes
// and Handler implements the operations of the tag: it converts the generated types to the
// types of internal/domain/resourcegroup and calls a resourcegroupapi.Ops, which the resource
// group store implements. An error that Ops returns is answered as a problem response; an item
// of a partial bulk operation that failed is in `failed`.
//
// The relations of a resource group (domain, project, user and storage volume) and the scoped
// search answer 501 until the Story that implements them (notimplemented.go).
package resourcegroupsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag resource-groups --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
