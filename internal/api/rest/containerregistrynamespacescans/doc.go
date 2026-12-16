// Package containerregistrynamespacescansrest is the REST side of the container-registry-namespace-scans tag. The OpenAPI source is
// api/openapi/container-registry-namespace-scans.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler reads one scan; the
// scan request and the webhook are in the tag of the namespace.
package containerregistrynamespacescansrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag container-registry-namespace-scans --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
