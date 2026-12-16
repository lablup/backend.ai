// Package userusagebucketsrest is the REST side of the user-usage-buckets tag. The OpenAPI source is
// api/openapi/user-usage-buckets.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handler implements the admin search, the scoped
// search and the admin aggregate; the API has no write.
package userusagebucketsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag user-usage-buckets --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
