// Package artifactrevisionsrest is the REST side of the artifact-revisions tag. The OpenAPI source is
// api/openapi/artifact-revisions.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler answers every
// path of the tag.
package artifactrevisionsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag artifact-revisions --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
