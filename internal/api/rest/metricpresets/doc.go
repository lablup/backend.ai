// Package metricpresetsrest is the REST side of the metric-presets tag. The OpenAPI source is
// api/openapi/metric-presets.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the
// presets, the categories and the three runs of a preset (the scoped execute, the execute over
// the whole system and the preview).
package metricpresetsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag metric-presets --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
