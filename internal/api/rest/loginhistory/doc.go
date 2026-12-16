// Package loginhistoryrest is the REST side of the login-history tag. The OpenAPI source is
// api/openapi/login-history.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler implements the
// generated strict server interface on the operations of loginhistoryapi.Ops.
package loginhistoryrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag login-history --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
