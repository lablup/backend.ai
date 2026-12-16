// Package resourcepoliciesrest is the REST side of the resource-policies tag. The OpenAPI source is
// api/openapi/resource-policies.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the routes
// of the tag; the handlers convert the request and call resourcepolicyapi.Ops. The replace of
// the resource group assignments calls resourcegroupapi.AssignmentOps (Deps.Assignments).
package resourcepoliciesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag resource-policies --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
