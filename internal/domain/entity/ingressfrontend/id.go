// Package ingressfrontend holds the field kinds and IDs of the address of an app and the means to
// access it. Their owner is the session or the deployment of the backend, and sqlc.yaml types the
// columns with them.
package ingressfrontend

import "github.com/lablup/backend.ai/internal/domain/entity"

// DefaultHTTPSPort is the port of an HTTP app that names none. Frontends share it.
const DefaultHTTPSPort = 443

// BackendKind is the field kind of a row of ingress_backends.
type BackendKind struct{}

// FieldType returns "ingress_backend".
func (BackendKind) FieldType() entity.Type { return "ingress_backend" }

// BackendID identifies an ingress backend.
type BackendID = entity.FieldID[BackendKind]

// Kind is the field kind of a row of ingress_frontends.
type Kind struct{}

// FieldType returns "ingress_frontend".
func (Kind) FieldType() entity.Type { return "ingress_frontend" }

// FrontendID identifies an ingress frontend.
type FrontendID = entity.FieldID[Kind]

// AccessTokenKind is the field kind of a row of ingress_access_tokens.
type AccessTokenKind struct{}

// FieldType returns "ingress_access_token".
func (AccessTokenKind) FieldType() entity.Type { return "ingress_access_token" }

// AccessTokenID identifies an access token of an ingress frontend.
type AccessTokenID = entity.FieldID[AccessTokenKind]

// AccessLoginKind is the field kind of a row of ingress_access_logins.
type AccessLoginKind struct{}

// FieldType returns "ingress_access_login".
func (AccessLoginKind) FieldType() entity.Type { return "ingress_access_login" }

// AccessLoginID identifies an access of a frontend by a login.
type AccessLoginID = entity.FieldID[AccessLoginKind]
