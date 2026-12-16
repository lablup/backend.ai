// Package notificationchannelsrest is the REST side of the notification-channels tag. The OpenAPI source is
// api/openapi/notification-channels.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. Handler is the strict server
// of the tag and Mount registers its routes. The test operation answers 501.
package notificationchannelsrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag notification-channels --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
