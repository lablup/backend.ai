// Package notificationrulesrest is the REST side of the notification-rules tag. The OpenAPI source is
// api/openapi/notification-rules.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Handler is the strict server
// of the tag and Mount registers its routes. The test operation answers 501.
package notificationrulesrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag notification-rules --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
