// Package managerrest is the REST side of the manager tag. The OpenAPI source is
// api/openapi/manager.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the route and
// Handler answers the version and the commit of the binary from a buildinfo.Info.
package managerrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag manager --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
