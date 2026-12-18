// Package usertokensrest is the REST side of the user-tokens tag. The OpenAPI source is
// api/openapi/user-tokens.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler implements the
// generated strict server interface on the operations of usertokenapi.Ops. The tag has no issue
// operation: the server issues a token with `manager token issue`. A user token has no GraphQL field: its
// users are the SDK, the CLI and automation (BEP-1093), which call REST.
package usertokensrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag user-tokens --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
