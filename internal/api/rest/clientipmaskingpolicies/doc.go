// Package clientipmaskingpoliciesrest is the REST side of the client-ip-masking-policies tag. The OpenAPI source is
// api/openapi/client-ip-masking-policies.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package clientipmaskingpoliciesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag client-ip-masking-policies --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
