// Package storageprofilesrest is the REST side of the storage-profiles tag. The OpenAPI source is
// api/openapi/storage-profiles.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package storageprofilesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag storage-profiles --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
