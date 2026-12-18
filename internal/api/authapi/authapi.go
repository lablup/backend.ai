// Package authapi holds the operations of the login the REST handler of `/v2/auth` calls.
package authapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/login"
)

// Ops are the operations of the login. Each takes no acting user: the request proves itself with
// a credential, a challenge or the session cookie it carries.
type Ops interface {
	// LoginOptions lists the login methods an anonymous caller may use.
	LoginOptions(ctx context.Context) ([]login.Option, error)
	// Discover returns the slug of the instance whose domain list holds the domain of the email
	// address, nil when none does.
	Discover(ctx context.Context, email string) (*string, error)
	// Login verifies a credential and answers the next step.
	Login(ctx context.Context, in login.Input) (login.Result, error)
	// Continue takes a step of a login with its challenge and the login-start cookie.
	Continue(ctx context.Context, in login.ContinueInput, start string) (login.Result, error)
	// State reissues the challenge of the login of the login-start cookie.
	State(ctx context.Context, start string) (login.Result, error)
	// Logout revokes the login session of the session cookie. It returns the address that ends
	// the session at the IdP, empty when there is none.
	Logout(ctx context.Context, session string) (string, error)
}
