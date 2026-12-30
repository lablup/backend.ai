// Package gatewayauth is the settings that make one authenticated Gateway (k8s) check every
// request with ext_authz (BEP-1092), shared by the Kubernetes runtime, which writes them, and the
// Manager api, which answers the check.
//
// Envoy adds the component Token to the check request in the header TokenHeader, replacing a
// header of the same name of the client. The header must not reach the app: the api names it in
// `x-envoy-auth-headers-to-remove` of every response that allows a request, and every
// HTTPRoute (k8s) of the Gateway removes it. One of the two alone leaks it on a route the
// settings do not apply to or on a route that is not written by Backend.AI.
//
// The api compares the value of TokenHeader with the token: a Gateway whose token setting is not
// applied sends the value of the client. The api answers on AuthPath (api/middleware.ExtAuthz).
package gatewayauth
