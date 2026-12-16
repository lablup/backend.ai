// Package entitysharesrest is the REST side of the entity-shares tag. The OpenAPI source is
// api/openapi/entity-shares.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler implements the
// generated strict server interface on the operations of entityshareapi.Ops.
package entitysharesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag entity-shares --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
