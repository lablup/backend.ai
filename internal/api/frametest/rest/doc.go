// Package rest is the REST side of the test entity: the handler of the frame tag and
// its Mount. The OpenAPI source is schema/frame.yaml; go generate bundles it with the
// shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/.
package rest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --src schema --tag frame --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
