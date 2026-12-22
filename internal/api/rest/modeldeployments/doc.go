// Package modeldeploymentsrest is the REST side of the model-deployments tag. The OpenAPI
// source is api/openapi/model-deployments.yaml; go generate bundles it with the shared schemas
// of api/openapi/components into gen/openapi.yaml and generates gen/. Mount mounts the tag.
package modeldeploymentsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag model-deployments --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
