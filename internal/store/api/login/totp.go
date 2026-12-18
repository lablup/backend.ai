package loginstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// refusal is the error of a self-service TOTP write that did not apply: the write rolls back and
// its audit entry is a failure. The writer keeps the verdict, and the store returns it as a value.
type refusal struct{ verdict login.TOTPVerdict }

func (r refusal) Error() string { return "the TOTP change is refused: " + string(r.verdict) }

// denyActingAs refuses a request that runs as another user than its requester: the TOTP key of a
// user is changed by the user itself. It is the entry of the writes, before anything is read.
func denyActingAs(ctx context.Context, op errcode.Operation) error {
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID {
		return errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the TOTP key is changed by the user itself")
	}
	return nil
}

// totpState reads the TOTP state of a user in the transaction, with the row locked. The bool is
// false when the user does not exist.
func (s *Store) totpState(ctx context.Context, tx pgx.Tx, user entity.UserID) (login.TOTPState, bool, error) {
	rows, err := s.q.LockLoginUserTOTP(ctx, tx, user)
	if err != nil || len(rows) == 0 {
		return login.TOTPState{}, false, err
	}
	row := rows[0]
	state := login.TOTPState{Activated: row.TotpActivated}
	if row.Password.Valid {
		state.PasswordHash = &row.Password.String
	}
	if row.TotpKey.Valid {
		if state.Key, err = s.totpKey.Decrypt(ctx, row.TotpKey.String); err != nil {
			return login.TOTPState{}, false, fmt.Errorf("read the TOTP key: %w", err)
		}
	}
	if row.TotpLastStep.Valid {
		step := row.TotpLastStep.Int64
		state.LastStep = &step
	}
	return state, true, nil
}

// applyTOTP decides the verification with the rule of the domain and writes the change of an
// accepted code. The user row is locked first, so two codes of one step do not both pass.
func (s *Store) applyTOTP(ctx context.Context, tx pgx.Tx, v login.TOTPVerification) (login.TOTPVerdict, error) {
	state, found, err := s.totpState(ctx, tx, v.User)
	if err != nil {
		return "", err
	}
	if !found {
		return login.TOTPWrongState, nil
	}
	verdict, change := v.Decide(state)
	if verdict != login.TOTPAccepted {
		return verdict, nil
	}
	switch change.Mode {
	case login.TOTPCheck:
		err = s.q.SetLoginUserTOTPStep(ctx, tx, sqlgen.SetLoginUserTOTPStepParams{ID: v.User, Step: pgtype.Int8{Int64: change.Step, Valid: true}})
	case login.TOTPEnroll, login.TOTPActivate:
		var key pgtype.Text
		if change.Mode == login.TOTPEnroll {
			stored, encErr := s.totpKey.Encrypt(ctx, change.Key)
			if encErr != nil {
				return "", fmt.Errorf("encrypt the TOTP key: %w", encErr)
			}
			key = pgtype.Text{String: stored, Valid: true}
		}
		err = s.q.ActivateLoginUserTOTP(ctx, tx, sqlgen.ActivateLoginUserTOTPParams{
			ID: v.User, Key: key, Now: timestamp(v.Now), Step: pgtype.Int8{Int64: change.Step, Valid: true},
		})
	case login.TOTPDisable:
		err = s.q.ClearLoginUserTOTP(ctx, tx, v.User)
	}
	if err != nil {
		return "", err
	}
	return login.TOTPAccepted, nil
}

// VerifyLoginTOTP checks the code of a login (TOTPCheck, TOTPEnroll) in one transaction as a
// pipeline.WriteAsLogin: the password verified before, so the caller has no acting user. An
// accepted code records its step, so it is used once. TOTPEnroll also activates the key, and has the
// audit entry of the change of the user.
func (s *Store) VerifyLoginTOTP(ctx context.Context, v login.TOTPVerification) (login.TOTPVerdict, error) {
	if v.Mode != login.TOTPCheck && v.Mode != login.TOTPEnroll {
		return "", fmt.Errorf("login store: the TOTP mode %q is not a login mode", v.Mode)
	}
	return writeLogin(ctx, s, "verify a TOTP code", verifyLoginTOTP{s: s, v: v})
}

type verifyLoginTOTP struct {
	s *Store
	v login.TOTPVerification
}

func (w verifyLoginTOTP) Write(ctx context.Context, tx pgx.Tx) (login.TOTPVerdict, error) {
	return w.s.applyTOTP(ctx, tx, w.v)
}

// Record names the user of an accepted code, the only verdict that wrote. A user that is gone has
// no write position.
func (w verifyLoginTOTP) Record(verdict login.TOTPVerdict) pipeline.LoginRecord {
	if verdict != login.TOTPAccepted {
		return pipeline.LoginRecord{}
	}
	rec := pipeline.LoginRecord{User: w.v.User}
	if w.v.Mode == login.TOTPEnroll {
		rec.Audits = []pipeline.LoginAudit{{
			Operation: login.ActivateTOTPOperation().Operation,
			Kind:      audit.KindSingleEntity,
			Targets:   []entity.RuntimeID{w.v.User.Runtime()},
			Detail:    "TOTP enrolled by the login",
		}}
	}
	return rec
}

// BeginTOTP stores a new key that is not activated for the acting user, as a pipeline.Write with
// the UPDATE of the user, after login.TOTPBegin.Decide accepted the current password. A key that
// was begun and not activated is replaced. A request that acts as another user is Forbidden.
func (s *Store) BeginTOTP(ctx context.Context, b login.TOTPBegin) (login.TOTPVerdict, error) {
	if err := denyActingAs(ctx, errcode.Create); err != nil {
		return "", err
	}
	w := &beginTOTP{s: s, b: b}
	v, err := pipeline.Write(ctx, s.env, w)
	return w.result(v, err)
}

type beginTOTP struct {
	s       *Store
	b       login.TOTPBegin
	refused login.TOTPVerdict
}

func (w *beginTOTP) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: login.EnrollTOTPOperation(), ID: w.b.User.Runtime()}
}

func (*beginTOTP) AuditDetail() string { return "TOTP key" }

// Write checks the password inside the transaction, with the user row locked: the gate has decided
// for the acting user by then, so the hash of no other user is computed. The lock is held for the
// time of one hash, and the self-service failure limit bounds the requests that reach it.
func (w *beginTOTP) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (login.TOTPVerdict, error) {
	state, found, err := w.s.totpState(ctx, tx, w.b.User)
	if err != nil {
		return "", err
	}
	if !found {
		w.refused = login.TOTPWrongState
		return "", refusal{verdict: w.refused}
	}
	if verdict := w.b.Decide(state); verdict != login.TOTPAccepted {
		w.refused = verdict
		return "", refusal{verdict: verdict}
	}
	stored, err := w.s.totpKey.Encrypt(ctx, w.b.Key)
	if err != nil {
		return "", fmt.Errorf("encrypt the TOTP key: %w", err)
	}
	if err := w.s.q.SetLoginUserTOTPKey(ctx, tx, sqlgen.SetLoginUserTOTPKeyParams{ID: w.b.User, Key: pgtype.Text{String: stored, Valid: true}}); err != nil {
		return "", err
	}
	return login.TOTPAccepted, nil
}

// ChangeTOTP checks the code of the acting user and activates the key it began (TOTPActivate) or
// removes the key it activated (TOTPDisable), as a pipeline.Write with the UPDATE of the user.
// A code that does not match or a user in another state gets the verdict and nothing is written.
// A request that acts as another user is Forbidden.
func (s *Store) ChangeTOTP(ctx context.Context, v login.TOTPVerification) (login.TOTPVerdict, error) {
	if v.Mode != login.TOTPActivate && v.Mode != login.TOTPDisable {
		return "", fmt.Errorf("login store: the TOTP mode %q is not a self-service mode", v.Mode)
	}
	if err := denyActingAs(ctx, errcode.Update); err != nil {
		return "", err
	}
	w := &changeTOTP{s: s, v: v}
	got, err := pipeline.Write(ctx, s.env, w)
	return w.result(got, err)
}

type changeTOTP struct {
	s       *Store
	v       login.TOTPVerification
	refused login.TOTPVerdict
}

func (w *changeTOTP) Requirement() rbac.Requirement {
	op := login.ActivateTOTPOperation()
	if w.v.Mode == login.TOTPDisable {
		op = login.DisableTOTPOperation()
	}
	return rbac.SingleRequirement{Op: op, ID: w.v.User.Runtime()}
}

func (*changeTOTP) AuditDetail() string { return "TOTP key" }

func (w *changeTOTP) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (login.TOTPVerdict, error) {
	verdict, err := w.s.applyTOTP(ctx, tx, w.v)
	if err != nil {
		return "", err
	}
	if verdict != login.TOTPAccepted {
		w.refused = verdict
		return "", refusal{verdict: verdict}
	}
	return verdict, nil
}

// result returns the verdict of a write: the one the writer refused with, or the accepted one.
func (w *beginTOTP) result(v login.TOTPVerdict, err error) (login.TOTPVerdict, error) {
	return resultOf(w.refused, v, err)
}

func (w *changeTOTP) result(v login.TOTPVerdict, err error) (login.TOTPVerdict, error) {
	return resultOf(w.refused, v, err)
}

// resultOf returns the verdict of a write. An error is the refusal of the writer only when it is
// the very error the body returned with the verdict the writer kept; the failure to record the
// audit entry or to commit, or an error of the body, is returned as an error and no verdict.
func resultOf(refused, v login.TOTPVerdict, err error) (login.TOTPVerdict, error) {
	if err != nil {
		if refused != "" && err == error(refusal{verdict: refused}) {
			return refused, nil
		}
		return "", fmt.Errorf("login store: change the TOTP: %w", err)
	}
	return v, nil
}
