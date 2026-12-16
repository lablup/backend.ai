// Package idlecheckersrest is the REST side of the idle-checkers tag. The OpenAPI source is
// api/openapi/idle-checkers.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the
// idle checkers, their bindings to the four scope types, the checker types and the exclude and
// include of the checks of sessions.
package idlecheckersrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag idle-checkers --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
