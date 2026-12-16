// Package userfairsharesrest is the REST side of the user-fair-shares tag. The OpenAPI source is
// api/openapi/user-fair-shares.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements every
// operation of the tag.
package userfairsharesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag user-fair-shares --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
