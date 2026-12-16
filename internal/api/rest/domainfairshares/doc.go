// Package domainfairsharesrest is the REST side of the domain-fair-shares tag. The OpenAPI source is
// api/openapi/domain-fair-shares.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements every
// operation of the tag.
package domainfairsharesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag domain-fair-shares --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
