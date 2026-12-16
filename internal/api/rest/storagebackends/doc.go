// Package storagebackendsrest is the REST side of the storage-backends tag. The OpenAPI source is
// api/openapi/storage-backends.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler maps the
// requests to the operations of storagebackendapi.
package storagebackendsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag storage-backends --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
