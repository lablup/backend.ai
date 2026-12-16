// Package credentialsrest is the REST side of the credentials tag. The OpenAPI source is
// api/openapi/credentials.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Handler
// in handler.go implements the operations and Mount registers the routes. checkCredential
// calls the check operation of Ops (internal/service/credential).
package credentialsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag credentials --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
