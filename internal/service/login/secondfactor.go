package loginservice

import (
	"context"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

func wrongCode(op errcode.Operation) error {
	return errcode.NewSystem(login.ErrorDomain, op, errcode.Unauthorized).WithMsg("the one-time code is not valid")
}

// secondFactorBlocked answers with 429 while the failures of the user and the client address of
// the request have reached the limit of the block (loginfailure.Policy).
func (f *Flow) secondFactorBlocked(ctx context.Context, p pending) error {
	blocked, err := f.d.Failures.Blocked(ctx, loginfailure.SecondFactorKey(p.facts.ID, clientIP(ctx)))
	if err != nil {
		return internal(p.op, err)
	}
	if blocked {
		f.writeHistory(ctx, login.History{UserID: p.facts.ID, DomainID: p.facts.DomainID, Result: login.HistoryBlocked, FailReason: "second factor", ClientIP: clientIPPtr(ctx)})
		return errcode.NewSystem(login.ErrorDomain, p.op, errcode.TooManyRequests).WithMsg("the login is blocked after too many failures")
	}
	return nil
}

// countSecondFactorFailure counts a code that was not valid for the user and the client address.
func (f *Flow) countSecondFactorFailure(ctx context.Context, p pending) {
	if err := f.d.Failures.Record(ctx, loginfailure.SecondFactorKey(p.facts.ID, clientIP(ctx))); err != nil {
		slog.WarnContext(ctx, "count a failed second factor", "error", err)
	}
	f.writeHistory(ctx, login.History{UserID: p.facts.ID, DomainID: p.facts.DomainID, Result: login.HistoryInvalidCredentials, FailReason: "second factor", ClientIP: clientIPPtr(ctx)})
}

func (f *Flow) clearSecondFactorFailures(ctx context.Context, p pending) {
	if err := f.d.Failures.Clear(ctx, loginfailure.SecondFactorKey(p.facts.ID, clientIP(ctx))); err != nil {
		slog.WarnContext(ctx, "clear the failure count of a second factor", "error", err)
	}
}

// secondFactorStep asks for the second factor: the code of the key of the user, or a new key to
// enroll with a code. A user that is blocked is not asked.
func (f *Flow) secondFactorStep(ctx context.Context, p pending, status login.Status) (login.Result, error) {
	if err := f.secondFactorBlocked(ctx, p); err != nil {
		return login.Result{}, err
	}
	if status != login.StatusSecondFactorSetup {
		return f.stepResult(ctx, p, stepSpec{status: status})
	}
	key, err := login.NewTOTPKey(f.d.Rand)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	result, err := f.stepResult(ctx, p, stepSpec{status: status, carry: key})
	if err != nil {
		return login.Result{}, err
	}
	enrollment := login.NewTOTPEnrollment(key, p.facts.Email)
	result.Step.TOTP = &enrollment
	return result, nil
}

// verifySecondFactor checks the code of a second factor step before its challenge is used up, so
// a wrong code leaves the challenge to try again; the failures are counted and the limit blocks
// the user. The code is the code of the key of the user, or of the key the setup step issued.
func (f *Flow) verifySecondFactor(ctx context.Context, p pending, ch login.Challenge, code string) error {
	if err := f.secondFactorBlocked(ctx, p); err != nil {
		return err
	}
	v := login.TOTPVerification{User: p.facts.ID, Mode: login.TOTPCheck, Code: code, Now: f.now()}
	if ch.Status == login.StatusSecondFactorSetup {
		if ch.Carry == "" {
			return login.InvalidChallenge(p.op)
		}
		v.Mode, v.Key = login.TOTPEnroll, ch.Carry
	}
	verdict, err := f.d.Store.VerifyLoginTOTP(ctx, v)
	if err != nil {
		return internal(p.op, err)
	}
	switch verdict {
	case login.TOTPAccepted:
		f.clearSecondFactorFailures(ctx, p)
		return nil
	case login.TOTPWrongCode:
		f.countSecondFactorFailure(ctx, p)
		return wrongCode(p.op)
	case login.TOTPWrongState:
	}
	// The user enrolled since the step was issued, or no longer has a key.
	return login.InvalidChallenge(p.op)
}

// selfActor is the acting user of a request on its own TOTP: a user that acts as itself.
func selfActor(ctx context.Context, op errcode.Operation) (requestctx.ActorUser, error) {
	a, ok := requestctx.ActorFrom(ctx)
	if !ok || a.Kind != requestctx.ActorKindUser {
		return requestctx.ActorUser{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Unauthorized).WithMsg("no acting user")
	}
	if a.Requester.ID != a.ActedAs.ID {
		return requestctx.ActorUser{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the TOTP key is changed by the user itself")
	}
	return a.ActedAs, nil
}

// EnrollTOTP begins the enrollment of a TOTP key for the acting user: it stores a new key that
// is not active and returns it. A key that was begun and not activated is replaced. A user that
// activated a key is a Conflict.
func (f *Flow) EnrollTOTP(ctx context.Context) (login.TOTPEnrollment, error) {
	const op = errcode.Create
	actor, err := selfActor(ctx, op)
	if err != nil {
		return login.TOTPEnrollment{}, err
	}
	facts, found, err := f.d.Store.UserByID(ctx, actor.ID)
	if err != nil {
		return login.TOTPEnrollment{}, internal(op, err)
	}
	if !found {
		return login.TOTPEnrollment{}, login.Unauthorized(op)
	}
	key, err := login.NewTOTPKey(f.d.Rand)
	if err != nil {
		return login.TOTPEnrollment{}, internal(op, err)
	}
	verdict, err := f.d.Store.BeginTOTP(ctx, actor.ID, key)
	if err != nil {
		return login.TOTPEnrollment{}, internal(op, err)
	}
	if verdict != login.TOTPAccepted {
		return login.TOTPEnrollment{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Conflict).WithMsg("the TOTP key is activated already")
	}
	return login.NewTOTPEnrollment(key, facts.Email), nil
}

// ActivateTOTP activates the key the acting user began with a code of it.
func (f *Flow) ActivateTOTP(ctx context.Context, code string) error {
	return f.changeTOTP(ctx, totpChange{mode: login.TOTPActivate, op: errcode.Update, wrongState: "no TOTP key was begun, or it is activated already"}, code)
}

// DisableTOTP removes the key of the acting user with a code of it.
func (f *Flow) DisableTOTP(ctx context.Context, code string) error {
	return f.changeTOTP(ctx, totpChange{mode: login.TOTPDisable, op: errcode.Purge, wrongState: "no TOTP key is activated"}, code)
}

// totpChange is a change of the TOTP key with a code: its mode, its operation and the answer to a
// user that is not in the state the mode needs.
type totpChange struct {
	mode       login.TOTPMode
	op         errcode.Operation
	wrongState string
}

func (f *Flow) changeTOTP(ctx context.Context, c totpChange, code string) error {
	op := c.op
	actor, err := selfActor(ctx, op)
	if err != nil {
		return err
	}
	facts, found, err := f.d.Store.UserByID(ctx, actor.ID)
	if err != nil {
		return internal(op, err)
	}
	if !found {
		return login.Unauthorized(op)
	}
	p := pending{op: op, facts: facts}
	if err := f.secondFactorBlocked(ctx, p); err != nil {
		return err
	}
	verdict, err := f.d.Store.ChangeTOTP(ctx, login.TOTPVerification{User: actor.ID, Mode: c.mode, Code: code, Now: f.now()})
	if err != nil {
		return internal(op, err)
	}
	switch verdict {
	case login.TOTPAccepted:
		f.clearSecondFactorFailures(ctx, p)
		return nil
	case login.TOTPWrongCode:
		f.countSecondFactorFailure(ctx, p)
		// A user with a session is not logged out by a wrong code, so it is not a 401.
		return errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("the one-time code is not valid")
	case login.TOTPWrongState:
	}
	return errcode.NewSystem(login.ErrorDomain, op, errcode.Conflict).WithMsg(c.wrongState)
}
