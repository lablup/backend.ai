// Package projectcontainerregistriesrest is the REST side of the project-container-registries tag. The OpenAPI source is
// api/openapi/project-container-registries.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. No handler is written and
// no route is mounted, so every path of the tag answers 404 until the Story of the entity
// implements the operations (api/AGENTS.md, "Implementing an entity").
package projectcontainerregistriesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag project-container-registries --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
