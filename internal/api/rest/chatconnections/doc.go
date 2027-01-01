// Package chatconnectionsrest is the REST side of the chat-connections tag. The OpenAPI source is
// api/openapi/chat-connections.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Mount registers the
// routes and Handler implements the operations of the tag: it converts the generated types
// to the types of internal/domain/chatconnection and calls a chatconnectionapi.Ops.
package chatconnectionsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag chat-connections --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
