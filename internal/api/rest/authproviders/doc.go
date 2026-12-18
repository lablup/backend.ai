// Package authprovidersrest is the REST side of the auth-providers tag. The OpenAPI source is
// api/openapi/auth-providers.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Every handler answers 501 (not implemented) until the login method management Story fills them in.
package authprovidersrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag auth-providers --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
