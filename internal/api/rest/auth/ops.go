package authrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/login"
)

// Ops are the operations of the login. The login operations take no acting user: the request
// proves itself with a credential, a challenge or the session cookie it carries. The TOTP
// operations (EnrollTOTP, ActivateTOTP, DisableTOTP) run as the acting user of the request.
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
	// EnrollTOTP begins the enrollment of a TOTP key for the acting user and returns the key. The
	// current password is required for a user that has one and not accepted for a user that has
	// none.
	EnrollTOTP(ctx context.Context, password *string) (login.TOTPEnrollment, error)
	// ActivateTOTP activates the key the acting user began with a code of it.
	ActivateTOTP(ctx context.Context, code string) error
	// DisableTOTP removes the key of the acting user with a code of it.
	DisableTOTP(ctx context.Context, code string) error
}
