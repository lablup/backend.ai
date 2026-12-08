// Package transitionhistoryrest is the REST side of the transition-history tag: the offset
// search and the cursor search of all records (POST /v2/transition-history/search and
// /v2/transition-history/search/cursor) and of the records of one target
// (POST /v2/transition-history/scoped/search and /v2/transition-history/scoped/search/cursor). The OpenAPI
// source is api/openapi/transition-history.yaml; go generate bundles it with the shared
// schemas of api/openapi/components into gen/openapi.yaml and generates gen/. Mount
// registers the routes and Handler converts between the generated types and the types of
// internal/domain/history.
package transitionhistoryrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag transition-history --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
