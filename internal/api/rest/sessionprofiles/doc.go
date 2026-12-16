// Package sessionprofilesrest is the REST side of the session-profiles tag. The OpenAPI source is
// api/openapi/session-profiles.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/.
// handler.go implements the operations, and Mount registers the routes of the tag.
package sessionprofilesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag session-profiles --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
