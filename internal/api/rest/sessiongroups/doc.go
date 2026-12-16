// Package sessiongroupsrest is the REST side of the session-groups tag. The OpenAPI source is
// api/openapi/session-groups.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it converts the generated types
// to the types of internal/domain/sessiongroup and calls a sessiongroupapi.Ops. A filter on
// the sessions of a group answers invalid input.
package sessiongroupsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag session-groups --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
