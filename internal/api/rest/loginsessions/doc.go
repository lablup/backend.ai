// Package loginsessionsrest is the REST side of the login-sessions tag. The OpenAPI source is
// api/openapi/login-sessions.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler implements the
// generated strict server interface on the operations of loginsessionapi.Ops. UnblockUserLogin
// calls the user store and renders the user it returns with the renderer of the users tag.
package loginsessionsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag login-sessions --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
