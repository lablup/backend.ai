// Package deploymentrevisionpresetsrest is the REST side of the deployment-revision-presets tag. The OpenAPI source is
// api/openapi/deployment-revision-presets.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The
// handler implements every operation of the tag.
package deploymentrevisionpresetsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag deployment-revision-presets --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
