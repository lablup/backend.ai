// Package metricpresetsrest is the REST side of the metric-presets tag. The OpenAPI source is
// api/openapi/metric-presets.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the
// presets and the categories; the execute and the preview of a preset answer 501.
package metricpresetsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag metric-presets --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
