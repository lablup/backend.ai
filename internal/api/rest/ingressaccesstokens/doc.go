// Package ingressaccesstokensrest is the REST side of the ingress-access-tokens tag. The
// OpenAPI source is api/openapi/ingress-access-tokens.yaml; go generate bundles it with the
// shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package ingressaccesstokensrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag ingress-access-tokens --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
