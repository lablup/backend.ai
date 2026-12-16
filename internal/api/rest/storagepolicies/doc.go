// Package storagepoliciesrest is the REST side of the storage-policies tag. The OpenAPI source is
// api/openapi/storage-policies.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package storagepoliciesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag storage-policies --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
