package loginservice

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// Continue takes a step of a login with the challenge of the step and its input. The challenge is
// used once and only with the login-start cookie of the browser that started the login: with
// another cookie it is not used up and the request is answered as an unknown challenge. A second
// factor step checks its code first: a wrong code is counted and leaves the challenge to try
// again.
func (f *Flow) Continue(ctx context.Context, in login.ContinueInput, start string) (login.Result, error) {
	const op = errcode.Create
	ref, ok := challengeRef(in.Challenge, start)
	if !ok {
		return login.Result{}, login.InvalidChallenge(op)
	}
	now := f.now()
	ch, found, err := f.d.Store.PeekChallenge(ctx, ref, now)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if found && ch.Status == login.StatusInputRequired {
		return f.continueInput(ctx, in, ref, ch)
	}
	if !found || ch.UserID == nil {
		return login.Result{}, login.InvalidChallenge(op)
	}
	p := pending{op: op, startHash: ref.StartCookieHash, external: ch.External, link: ch.Link, redirect: ch.Link != nil || ch.External != (login.ExternalSession{})}
	switch ch.Status {
	case login.StatusPasswordChangeRequired:
		if in.NewPassword == nil {
			return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("new_password is required")
		}
		p.newPassword = in.NewPassword
	case login.StatusSessionLimit:
		if len(in.EndSessionIDs) == 0 {
			return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("end_session_ids is required")
		}
		p.endSessions = in.EndSessionIDs
	case login.StatusSecondFactorRequired, login.StatusSecondFactorSetup:
		if in.Code == nil {
			return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("code is required")
		}
	case login.StatusLinkRequired:
		if in.ConfirmLink == nil {
			return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("confirm_link is required")
		}
		if ch.Link == nil {
			return login.Result{}, login.InvalidChallenge(op)
		}
	case login.StatusAuthenticated, login.StatusInputRequired, login.StatusRedirect:
		return login.Result{}, notImplemented(op, "this step of the login is not available yet")
	}
	facts, found, err := f.d.Store.UserByID(ctx, *ch.UserID)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	inst, instFound, err := f.d.Store.InstanceByID(ctx, ch.ProviderID)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found || !instFound || !f.usable(inst) {
		return login.Result{}, login.InvalidChallenge(op)
	}
	if !inst.Enabled && !facts.IsSuperadmin {
		return login.Result{}, login.Unauthorized(op)
	}
	if !facts.MayLogin() {
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	}
	if p.newPassword != nil && facts.PasswordHash != nil && login.VerifyPassword(*facts.PasswordHash, *p.newPassword) {
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("the new password is the current password")
	}
	p.inst, p.facts = inst, facts
	if in.Code != nil && (ch.Status == login.StatusSecondFactorRequired || ch.Status == login.StatusSecondFactorSetup) {
		if err := f.verifySecondFactor(ctx, p, ch, *in.Code); err != nil {
			return login.Result{}, err
		}
	}
	if _, used, err := f.d.Store.ConsumeChallenge(ctx, ref, now); err != nil {
		return login.Result{}, internal(op, err)
	} else if !used {
		return login.Result{}, login.InvalidChallenge(op)
	}
	if p.link != nil {
		if ch.Status != login.StatusLinkRequired {
			// The second factor of the account to link to is done: the link is asked next.
			return f.stepResult(ctx, p, stepSpec{status: login.StatusLinkRequired})
		}
		if err := f.confirmLink(ctx, p, *in.ConfirmLink); err != nil {
			return login.Result{}, err
		}
		// The steps that follow no longer hold the link.
		p.link = nil
	}
	return f.advance(ctx, p)
}

// State reads the step of the login of the login-start cookie. The store keeps the hash of a
// challenge only, so the step carries a new challenge and the earlier one stops working.
func (f *Flow) State(ctx context.Context, start string) (login.Result, error) {
	const op = errcode.Read
	none := errcode.NewSystem(login.ErrorDomain, op, errcode.NotFound).WithMsg("no login is in progress")
	startHash, ok := login.HashSecret(start)
	if !ok {
		return login.Result{}, none
	}
	now := f.now()
	challenge, err := login.NewSecret(f.d.Rand)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	expires := now.Add(f.d.Options.ChallengeTTL)
	ch, found, err := f.d.Store.ReissueChallenge(ctx, login.Reissue{StartCookieHash: startHash, NewTokenHash: challenge.Hash, ExpiresAt: expires}, now)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found {
		return login.Result{}, none
	}
	step := login.Step{Status: ch.Status, Challenge: challenge.Value, ExpiresAt: &expires, Link: linkOf(ch.Link)}
	switch {
	case ch.Status == login.StatusSecondFactorSetup && ch.UserID != nil && len(ch.Carry) > 0:
		facts, found, err := f.d.Store.UserByID(ctx, *ch.UserID)
		if err != nil {
			return login.Result{}, internal(op, err)
		}
		if found {
			enrollment := login.NewTOTPEnrollment(string(ch.Carry), facts.Email)
			step.TOTP = &enrollment
		}
	case ch.Status == login.StatusInputRequired:
		carry, err := login.DecodeCarry(ch.Carry)
		if err != nil {
			return login.Result{}, internal(op, err)
		}
		step.Prompt, step.Fields = carry.Prompt, carry.Fields
	}
	if ch.Status == login.StatusSessionLimit && ch.UserID != nil {
		if step.Sessions, err = f.d.Store.ActiveSessions(ctx, *ch.UserID, now); err != nil {
			return login.Result{}, internal(op, err)
		}
	}
	return login.Result{Step: step}, nil
}

// Logout revokes the login session of the token and returns the address that ends the session at
// the IdP, empty when the method has none. A token that names no active session is Unauthorized.
func (f *Flow) Logout(ctx context.Context, session string) (string, error) {
	const op = errcode.SoftDelete
	hash, ok := login.HashSecret(session)
	if !ok {
		return "", login.Unauthorized(op)
	}
	revoked, err := f.d.Store.RevokeSession(ctx, hash, clientIPPtr(ctx), f.now())
	if err != nil {
		return "", internal(op, err)
	}
	if !revoked.Found {
		return "", errcode.NewSystem(login.ErrorDomain, op, errcode.Unauthorized).WithMsg("the request has no valid session")
	}
	return f.logoutURL(ctx, revoked), nil
}

func challengeRef(challenge, start string) (login.ChallengeRef, bool) {
	token, ok := login.HashSecret(challenge)
	if !ok {
		return login.ChallengeRef{}, false
	}
	startHash, ok := login.HashSecret(start)
	if !ok {
		return login.ChallengeRef{}, false
	}
	return login.ChallengeRef{TokenHash: token, StartCookieHash: startHash}, true
}
