// Package middleware holds the HTTP middleware: request id, log, panic recovery, and
// authentication that puts the rbac.Principal in the request context. It makes no
// decision about an operation. It imports internal/domain/rbac.
package middleware
