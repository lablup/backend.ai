// Package systemsessionenvironsrest is the REST side of the system-session-environs tag. The
// OpenAPI source is api/openapi/system-session-environs.yaml; go generate bundles it with the
// shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/. Mount
// registers the routes and Handler implements the operations of the tag: it converts the
// generated types to the types of internal/domain/systemsessionenviron and calls a
// systemsessionenvironapi.Ops.
package systemsessionenvironsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag system-session-environs --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
