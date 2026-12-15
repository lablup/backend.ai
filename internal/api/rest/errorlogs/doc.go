// Package errorlogsrest is the REST side of the error-logs tag. The OpenAPI source is
// api/openapi/error-logs.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it converts the generated types
// to the types of internal/domain/errorlog and calls an errorlogapi.Ops. The get, update and
// partial bulk update answer not implemented.
package errorlogsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag error-logs --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
