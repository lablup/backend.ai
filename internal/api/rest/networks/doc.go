// Package networksrest is the REST side of the networks tag. The OpenAPI source is
// api/openapi/networks.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the routes
// and Handler implements the operations of the tag: it converts the generated types to the
// types of internal/domain/network and calls a networkapi.Ops.
package networksrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag networks --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
