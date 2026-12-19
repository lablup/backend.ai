package loginservice

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
)

// VerifiedWithACR runs the end of a login of the instance for the user as a method that reports
// the ACR does. The password method reports none, so no login reaches this path with one yet.
func (f *Flow) VerifiedWithACR(ctx context.Context, inst login.Instance, user, acr string) (login.Result, error) {
	a := attempt{inst: inst, username: "acr", key: loginfailure.CredentialKey(inst.Slug, "acr", clientIP(ctx))}
	return f.verified(ctx, a, user, acr)
}
