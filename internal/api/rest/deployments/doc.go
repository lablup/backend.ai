// Package deploymentsrest is the REST side of the deployments tag. The OpenAPI source is
// api/openapi/deployments.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount mounts the
// tag. Get, admin search, update, partial bulk update, terminate and partial bulk terminate
// are implemented; every other path answers 501 (unimplemented.go) until its operation is
// written (api/AGENTS.md, "Implementing an entity").
package deploymentsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag deployments --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
