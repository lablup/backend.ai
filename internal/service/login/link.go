package loginservice

import (
	"context"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// The link of an external account (the policy reauth_link) is a step of the login that does not
// depend on the method: a callback or a credential that finds an identity with no link holds it
// in a link_required challenge, the browser logs in to the existing account with the credential
// of a method that takes a challenge, and the user confirms the link.
//
//  1. link_required with no user: the challenge holds the external account. `login` with the
//     challenge verifies the credential of the account to link to.
//  2. the second factor of the instance of the external account and of the user, as the callback
//     of an account with a link asks it (second_factor_required or second_factor_setup_required).
//  3. link_required with the user: `login/continue` with confirm_link links the account, and the
//     login goes on to its steps and the session.

// linkStep is the first link_required challenge a credential login came with.
type linkStep struct {
	ref login.ChallengeRef
	ch  login.Challenge
}

// linkStep reads the challenge of a credential login that logs in to link. A login with no
// challenge is a plain login.
func (f *Flow) linkStep(ctx context.Context, in login.Input) (*linkStep, error) {
	const op = errcode.Create
	if in.Challenge == "" {
		return nil, nil
	}
	ref, ok := challengeRef(in.Challenge, in.Start)
	if !ok {
		return nil, login.InvalidChallenge(op)
	}
	ch, found, err := f.d.Store.PeekChallenge(ctx, ref, f.now())
	if err != nil {
		return nil, internal(op, err)
	}
	if !found || ch.Status != login.StatusLinkRequired || ch.UserID != nil || ch.Link == nil {
		return nil, login.InvalidChallenge(op)
	}
	return &linkStep{ref: ref, ch: ch}, nil
}

// askLinkConfirmation takes the account that logged in as the account to link to: it uses up the
// first challenge and asks the user to confirm the link.
func (f *Flow) askLinkConfirmation(ctx context.Context, facts login.Facts, l linkStep) (login.Result, error) {
	const op = errcode.Create
	idp, found, err := f.d.Store.InstanceByID(ctx, l.ch.ProviderID)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found || !f.usable(idp) {
		return login.Result{}, login.InvalidChallenge(op)
	}
	if _, used, err := f.d.Store.ConsumeChallenge(ctx, l.ref, f.now()); err != nil {
		return login.Result{}, internal(op, err)
	} else if !used {
		return login.Result{}, login.InvalidChallenge(op)
	}
	p := pending{op: op, inst: idp, facts: facts, startHash: l.ref.StartCookieHash, external: l.ch.External, link: l.ch.Link}
	// The second factor is that of the existing account. The ACR of the external identity is the
	// word of an IdP account that is not proven to be the owner of this account, so it skips nothing.
	switch facts.SecondFactor(idp, "") {
	case login.SecondFactorVerify:
		return f.secondFactorStep(ctx, p, login.StatusSecondFactorRequired)
	case login.SecondFactorEnroll:
		return f.secondFactorStep(ctx, p, login.StatusSecondFactorSetup)
	case login.SecondFactorNone:
	}
	return f.stepResult(ctx, p, stepSpec{status: login.StatusLinkRequired})
}

// confirmLink takes the answer to the second link_required step: false ends the login, and true
// links the external account to the user.
func (f *Flow) confirmLink(ctx context.Context, p pending, confirm bool) error {
	if !confirm {
		return errcode.NewSystem(login.ErrorDomain, p.op, errcode.Forbidden).WithMsg("the external account was not linked")
	}
	got, err := f.d.Identities.Link(ctx, p.inst.ID, p.link.External, p.facts.ID)
	if err != nil {
		return internal(p.op, err)
	}
	if got.Kind != login.ResolvedUser {
		slog.InfoContext(ctx, "an external account was not linked", "resolution", got.Kind)
		return errcode.NewSystem(login.ErrorDomain, p.op, errcode.Forbidden).WithMsg("the external account cannot be linked to this account")
	}
	return nil
}

// linkOf is the link of a step.
func linkOf(l *login.PendingLink) *login.Link {
	if l == nil {
		return nil
	}
	return &login.Link{Issuer: l.External.Issuer, AccountName: l.External.AccountName()}
}
