// Package deploymentgroupsrest is the REST side of the deployment-groups tag. The OpenAPI
// source is api/openapi/deployment-groups.yaml; go generate bundles it with the shared schemas
// of api/openapi/components into gen/openapi.yaml and generates gen/. Mount mounts the tag.
package deploymentgroupsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag deployment-groups --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
