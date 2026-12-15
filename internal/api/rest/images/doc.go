// Package imagesrest is the REST side of the images tag. The OpenAPI source is
// api/openapi/images.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Handler implements the
// generated strict server interface on imageapi.Ops, and Mount registers the routes. The
// three paths of other entities (PurgeAgentImages, SearchImageInstalledAgents, ScanImage)
// answer 501 until the entity of the agent and the scan exist.
package imagesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag images --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
