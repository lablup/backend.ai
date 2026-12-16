// Package sessiontemplatesrest is the REST side of the session-templates tag. The OpenAPI source is
// api/openapi/session-templates.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler runs the
// operations of sessiontemplateapi.Ops, and the session template slot of internal/manager/app
// mounts it.
package sessiontemplatesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag session-templates --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
