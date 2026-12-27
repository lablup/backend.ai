// Package recipesrest is the REST side of the recipes tag. The OpenAPI source is
// api/openapi/recipes.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The Handler runs the
// operations of recipeapi.Ops, and the recipe slot of internal/manager/app mounts it.
package recipesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag recipes --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
