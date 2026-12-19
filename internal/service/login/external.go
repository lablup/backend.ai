package loginservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// inputRequired answers a method that needs more input: the challenge keeps the name entered and
// what the method keeps, so the next request continues the same login, and the answer asks for
// the fields.
func (f *Flow) inputRequired(ctx context.Context, a attempt, in login.InputRequest) (login.Result, error) {
	const op = errcode.Create
	steps := a.inputSteps + 1
	if steps > f.d.Options.MaxInputSteps {
		// A method that keeps asking is a login that does not end: it fails like a wrong credential.
		f.countFailure(ctx, a, login.HistoryInvalidCredentials, "the login method asked for input too many times")
		return login.Result{}, login.Unauthorized(op)
	}
	carry, err := login.Carry{Username: a.username, Method: in.Carry, Prompt: in.Prompt, Fields: in.Fields, Steps: steps}.Encode()
	if err != nil {
		return login.Result{}, internal(op, fmt.Errorf("encode the carry of the login: %w", err))
	}
	p := pending{op: op, inst: a.inst, startHash: a.startHash, input: &inputStep{carry: carry, prompt: in.Prompt, fields: in.Fields}}
	return f.stepResult(ctx, p, stepSpec{status: login.StatusInputRequired})
}

// external links the identity an external method verified to a user and goes on with the user.
// A rejection of the instance is the answer of a credential that does not verify, counted as one.
func (f *Flow) external(ctx context.Context, a attempt, ext login.External) (login.Result, error) {
	const op = errcode.Create
	resolved, err := f.d.Identities.Resolve(ctx, a.inst.ID, ext)
	if err != nil {
		return login.Result{}, internal(op, fmt.Errorf("link the external identity: %w", err))
	}
	switch resolved.Kind {
	case login.ResolvedDenied:
		f.countFailure(ctx, a, login.HistoryRejectedByPolicy, "")
		return login.Result{}, login.Unauthorized(op)
	case login.ResolvedInactive, login.ResolvedApprovalPending:
		return login.Result{}, f.inactive(ctx, resolved)
	case login.ResolvedLinkRequired:
		// The credential verified: the failures it was counted by are over (a callback clears its own).
		if !a.redirect {
			if err := f.d.Failures.Clear(ctx, a.key); err != nil {
				slog.WarnContext(ctx, "clear the failure count of a login", "error", err)
			}
		}
		return f.stepResult(ctx, pending{
			op: op, inst: a.inst, startHash: a.startHash, external: a.session, redirect: a.redirect, link: &login.PendingLink{External: ext},
		}, stepSpec{status: login.StatusLinkRequired})
	case login.ResolvedUser:
	}
	facts, found, err := f.d.Store.UserByID(ctx, resolved.UserID)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found {
		return login.Result{}, login.Unauthorized(op)
	}
	acr := ext.ACR
	if resolved.Linked {
		// The identity was linked to this existing account by this login: the ACR of the IdP
		// account is not the word of the owner of the account.
		acr = ""
	}
	return f.proceed(ctx, a, facts, acr)
}

// inactive answers the login of a user that is not active, or waits for approval, and writes the
// history row of the user.
func (f *Flow) inactive(ctx context.Context, r login.Resolved) error {
	const op = errcode.Create
	facts, found, err := f.d.Store.UserByID(ctx, r.UserID)
	if err != nil {
		return internal(op, err)
	}
	if found {
		f.writeHistory(ctx, login.History{UserID: facts.ID, DomainID: facts.DomainID, Result: login.HistoryUserInactive, ClientIP: clientIPPtr(ctx)})
	}
	return errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
}

// continueInput takes the input a method asked for. The challenge holds no user yet: its carry
// has the name entered and what the method kept.
func (f *Flow) continueInput(ctx context.Context, in login.ContinueInput, ref login.ChallengeRef, ch login.Challenge) (login.Result, error) {
	const op = errcode.Create
	if in.Inputs == nil {
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("inputs is required")
	}
	inst, found, err := f.d.Store.InstanceByID(ctx, ch.ProviderID)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found || !f.usable(inst) {
		return login.Result{}, login.InvalidChallenge(op)
	}
	carry, err := login.DecodeCarry(ch.Carry)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	a := attempt{inst: inst, username: carry.Username, key: loginKeyOf(ctx, inst, carry.Username), startHash: ref.StartCookieHash, inputSteps: carry.Steps}
	blocked, err := f.d.Failures.Blocked(ctx, a.key)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if blocked {
		f.history(ctx, a, login.HistoryBlocked, "")
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.TooManyRequests).WithMsg("the login is blocked after too many failures")
	}
	m, err := f.method(inst)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if m.Form() != login.FormCredential {
		return login.Result{}, internal(op, errors.New("the method of the instance is not a credential method"))
	}
	if _, used, err := f.d.Store.ConsumeChallenge(ctx, ref, f.now()); err != nil {
		return login.Result{}, internal(op, err)
	} else if !used {
		return login.Result{}, login.InvalidChallenge(op)
	}
	verdict, err := m.Continue(ctx, carry.Method, carry.Accepted(in.Inputs))
	if err != nil {
		return login.Result{}, internal(op, fmt.Errorf("the credential method failed: %w", err))
	}
	return f.answered(ctx, a, verdict)
}
