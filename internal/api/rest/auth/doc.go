// Package authrest is the REST side of the auth tag. The OpenAPI source is
// api/openapi/auth.yaml; go generate bundles it with the shared schemas of
// api/openapi/components into gen/openapi.yaml and generates gen/. The handlers of login-options, discover, login, login/continue, login/state, logout and the TOTP enrollment of the acting user (totp/enroll, totp/activate, totp/disable) are implemented; the redirect start, the callbacks and the back-channel logout answer 501 (not implemented) until the login method Stories fill them in.
package authrest

//go:generate go run github.com/lablup/backend.ai/tools/apischema bundle --root ../../../.. --tag auth --out gen/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml gen/openapi.yaml
