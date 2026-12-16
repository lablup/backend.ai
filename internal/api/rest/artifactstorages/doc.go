// Package artifactstoragesrest is the REST side of the artifact-storages tag. The OpenAPI source is
// api/openapi/artifact-storages.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler maps the
// requests to the operations of artifactstorageapi.
package artifactstoragesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag artifact-storages --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
