// Package appconfigsrest is the REST side of the app-configs tag. The OpenAPI source is
// api/openapi/app-configs.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it calls an
// appconfigapi.MergedOps for the merged read of the acting user and the public read.
package appconfigsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag app-configs --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
