// Package storageproxyapi is the REST side of the operation requests of the Storage Proxy
// api. It is not under api/rest, which holds the tags of the Manager API. The OpenAPI source
// is api/storageproxy/storage-proxy.yaml, not api/openapi: the Storage Proxy is a separate
// service, so api/openapi.yaml does not include it. go generate bundles the source with the
// shared schemas of api/openapi/components into gen/openapi.yaml and generates gen/. The
// request file, the state file and the HMAC are internal/domain/storageproxy.
package storageproxyapi

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../.. --src ../../../api/storageproxy --tag storage-proxy --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
