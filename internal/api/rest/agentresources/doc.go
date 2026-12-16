// Package agentresourcesrest is the REST side of the agent-resources tag. The OpenAPI source is
// api/openapi/agent-resources.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/.
package agentresourcesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag agent-resources --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
