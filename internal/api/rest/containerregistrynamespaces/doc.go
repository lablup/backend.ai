// Package containerregistrynamespacesrest is the REST side of the container-registry-namespaces tag. The OpenAPI source is
// api/openapi/container-registry-namespaces.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler answers create,
// get, update, update of is_global, search and aggregate; the other operations answer 501 until
// they are implemented.
package containerregistrynamespacesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag container-registry-namespaces --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
