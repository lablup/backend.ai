// Package containerregistriesrest is the REST side of the container-registries tag. The OpenAPI source is
// api/openapi/container-registries.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler answers every
// operation of the tag.
package containerregistriesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag container-registries --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
