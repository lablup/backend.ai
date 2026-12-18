// Package middleware holds the HTTP middleware: request id, client address, log, panic recovery, and
// authentication that puts the requestctx.Actor in the request context, and the
// write positions of the acting user (BEP-1094), and the paths served without authentication (OpenPaths).
// BearerAuthenticator identifies the caller by a user token the server issued (BEP-1093). It makes no
// decision about an operation. A failure answers through rest/problem. It imports
// internal/domain/entity, internal/domain/errcode, internal/domain/rbac, internal/domain/requestctx, internal/domain/usertoken and internal/api/rest/problem.
package middleware
