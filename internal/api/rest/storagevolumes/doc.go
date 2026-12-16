// Package storagevolumesrest is the REST side of the storage-volumes tag. The OpenAPI source is
// api/openapi/storage-volumes.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler maps the
// requests to the operations of storagevolumeapi.
package storagevolumesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag storage-volumes --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
