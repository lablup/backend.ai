// Package containerregistrynamespacesrest is the REST side of the container-registry-namespaces tag. The OpenAPI source is
// api/openapi/container-registry-namespaces.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler answers every
// operation of the tag.
package containerregistrynamespacesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag container-registry-namespaces --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
