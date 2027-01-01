package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

// TokenStore is what the bearer authenticator reads and writes of the user tokens.
type TokenStore interface {
	// Lookup reads the credential of a token row and of its user. The bool is false when no such
	// row exists.
	Lookup(ctx context.Context, id entity.UserTokenID) (usertoken.Credential, bool, error)
	// SystemRole maps the role of the user of a credential. It fails for a role it does not know.
	SystemRole(userRole string) (rbac.SystemRole, error)
	// Touch records the last use of a token unless it was recorded in the last minInterval.
	Touch(ctx context.Context, id entity.UserTokenID, minInterval time.Duration) error
}

// BearerAuthenticator identifies the caller by a token of `Authorization: Bearer <token>` that
// the server issued (BEP-1093). The token text must be of the format with a correct checksum, its
// row must exist and match the hash, the token must be neither revoked nor expired, and its
// user must be active. Each failure answers the same 401, so the response tells nothing of which
// check failed.
type BearerAuthenticator struct {
	store    TokenStore
	now      func() time.Time
	interval time.Duration
}

// NewBearerAuthenticator returns the authenticator over store. now is the clock, and the last use
// of a token is recorded at most once in lastUsedInterval.
func NewBearerAuthenticator(store TokenStore, now func() time.Time, lastUsedInterval time.Duration) *BearerAuthenticator {
	return &BearerAuthenticator{store: store, now: now, interval: lastUsedInterval}
}

const invalidTokenMessage = "the token is not valid"

func unauthorized() error {
	return errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg(invalidTokenMessage)
}

// Authenticate returns the user of the token of r.
func (b *BearerAuthenticator) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	got, err := b.Identify(r)
	return got.User, err
}

// tokenMethod is the authentication method of a token of kind.
func tokenMethod(kind usertoken.Kind) requestctx.AuthMethod {
	switch kind {
	case usertoken.KindPersonal:
		return requestctx.AuthMethodPersonalToken
	case usertoken.KindCLI:
		return requestctx.AuthMethodCLIToken
	}
	return requestctx.AuthMethodUnknown
}

// Identify returns the user of the token of r and the kind of the token as the method.
func (b *BearerAuthenticator) Identify(r *http.Request) (Identity, error) {
	text, ok := usertoken.BearerToken(r.Header.Get("Authorization"))
	if !ok {
		return Identity{}, unauthorized()
	}
	parsed, err := usertoken.Parse(text)
	if err != nil {
		return Identity{}, unauthorized()
	}
	ctx := r.Context()
	id := entity.NewFieldID[entity.UserTokenKind](parsed.ID)
	cred, found, err := b.store.Lookup(ctx, id)
	if err != nil {
		return Identity{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	now := b.now()
	if !found || cred.Check(parsed, now) != nil {
		return Identity{}, unauthorized()
	}
	if cred.NeedsTouch(now, b.interval) {
		if err := b.store.Touch(ctx, id, b.interval); err != nil {
			slog.WarnContext(ctx, "record the last use of a token", "error", err)
		}
	}
	role, err := b.store.SystemRole(cred.UserRole)
	if err != nil {
		return Identity{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	user := requestctx.ActorUser{ID: cred.UserID, Role: role, DomainID: cred.DomainID}
	return Identity{User: user, Method: tokenMethod(cred.Kind)}, nil
}
