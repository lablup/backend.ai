// Package globalsettingsrest is the REST side of the global-settings tag. The OpenAPI source is
// api/openapi/global-settings.yaml; go generate bundles it into gen/openapi.yaml and generates
// gen/. Mount registers the route and Handler reads through globalsettingsapi.Ops.
package globalsettingsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag global-settings --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
