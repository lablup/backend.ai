// Package middleware holds the HTTP middleware: request id, client address, log, panic recovery, and
// authentication that puts the requestctx.Actor in the request context, and the
// write positions of the acting user (BEP-1094), and the paths served without authentication (OpenPaths).
// BearerAuthenticator identifies the caller by a user token the server issued (BEP-1093).
// SessionAuthenticator identifies it by the login session cookie (BEP-1101), and EitherAuthenticator
// picks the bearer or the session by the Authorization header. Each of them is a MethodAuthenticator:
// the actor holds the authentication method, and it is unknown for any other Authenticator. OriginCheck rejects a write request of
// a browser from another origin when it has no Authorization header, and RequireJSON a body that is
// not application/json. ExtAuthz answers the Envoy ext_authz request of an app request by its
// access token or its app cookie (BEP-1092), sends a page it does not allow to the login check, and
// takes the code of that check at the callback of the app address;
// its path is outside /api and this chain. AppLogin is that login check under /api: a browser opens
// it, it authenticates the session cookie itself and its store decides the UPDATE of the ingress.
// ActAs runs a request of a superadmin's login session as the user of the ActAsHeader, and
// AppLogin refuses that header.
// None of the others decides an operation. A failure answers through rest/problem. It imports internal/domain/entity (and
// entity/ingressfrontend), internal/domain/errcode, internal/domain/gatewayauth,
// internal/domain/ingressfrontend, internal/domain/login, internal/domain/rbac,
// internal/domain/requestctx, internal/domain/usertoken and internal/api/rest/problem.
package middleware
