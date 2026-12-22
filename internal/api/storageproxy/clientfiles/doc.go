// Package clientfiles is the generated server of the file requests of the clients to the Storage
// Proxy api. The OpenAPI source is api/storageproxy/client-files.yaml; go generate bundles it with
// the shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/.
package clientfiles

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --src ../../../../api/storageproxy --tag client-files --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
