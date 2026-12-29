package loginservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// Deps are what the app builds once and gives the login.
type Deps struct {
	Store    Store
	Failures Failures
	// Methods makes the login methods of the instances.
	Methods login.Methods
	// Rand is the source of the secrets of the login and Now its clock.
	Rand io.Reader
	Now  func() time.Time
	// Hasher makes the hash of a new password.
	Hasher user.PasswordHasher
	// Bcrypt checks the bcrypt values the v1 manager stored.
	Bcrypt login.Bcrypt
	// Identities links the external identity of a credential or redirect method to a user.
	Identities Identities
	Options    login.Options
	// Redirect holds the addresses of the redirect logins.
	Redirect login.RedirectOptions
}

// Flow is the login of core. Build it with New.
type Flow struct {
	d Deps
}

// New returns the Flow.
func New(d Deps) (*Flow, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("login flow: Store is required")
	case d.Failures == nil:
		return nil, errors.New("login flow: Failures is required")
	case d.Methods == nil:
		return nil, errors.New("login flow: Methods is required")
	case d.Rand == nil || d.Now == nil:
		return nil, errors.New("login flow: Rand and Now are required")
	case d.Hasher == nil:
		return nil, errors.New("login flow: Hasher is required")
	case d.Bcrypt == nil:
		return nil, errors.New("login flow: Bcrypt is required")
	case d.Identities == nil:
		return nil, errors.New("login flow: Identities is required")
	}
	if err := d.Options.Validate(); err != nil {
		return nil, fmt.Errorf("login flow: %w", err)
	}
	return &Flow{d: d}, nil
}

func (f *Flow) now() time.Time { return f.d.Now() }

func internal(op errcode.Operation, err error) error {
	return errcode.NewSystem(login.ErrorDomain, op, errcode.Internal).Wrap(err)
}

func notImplemented(op errcode.Operation, msg string) error {
	return errcode.NewSystem(login.ErrorDomain, op, errcode.NotImplemented).WithMsg(msg)
}

// clientIP is the address of the request. A request that has none counts under the unspecified
// address, so the failure limit still applies to it.
func clientIP(ctx context.Context) netip.Addr {
	if ip, ok := requestctx.ClientIPFrom(ctx); ok {
		return ip
	}
	return netip.IPv6Unspecified()
}

func clientIPPtr(ctx context.Context) *netip.Addr {
	if ip, ok := requestctx.ClientIPFrom(ctx); ok {
		return &ip
	}
	return nil
}

// usable reports whether an instance takes a login: it is enabled and its kind is enabled, or it
// is the built-in password instance, which a superadmin uses while it is disabled.
func (f *Flow) usable(inst login.Instance) bool {
	if !f.d.Methods.Enabled(inst.Kind) {
		return false
	}
	return inst.Enabled || authprovider.IsBuiltin(inst.Slug)
}

// method makes the method of an instance from its kind.
func (f *Flow) method(inst login.Instance) (login.Method, error) {
	return f.d.Methods.Open(inst)
}

// attempt is one credential login: what its failures are counted by.
type attempt struct {
	inst     login.Instance
	username string
	key      loginfailure.Key
	// startHash is the hash of the login-start cookie of the browser. Nil for the first request
	// of a login, which issues the cookie.
	startHash []byte
	// inputSteps is how many input_required steps the login has taken before this request.
	inputSteps int
	// password is the entered password of a credential login.
	password string
	// link is the first link_required step of a login that logs in to link an external account.
	link *linkStep
	// session is what the IdP gave a redirect login: its session keeps it. Zero for a credential login.
	session login.ExternalSession
	// redirect is true for a login that came back from the IdP.
	redirect bool
}

// local reports whether the entered name is the name of a user of the database: the built-in
// password instance takes one. The name entered at an external method is the name at its
// directory, and no user of the database is named by it.
func (a attempt) local() bool { return a.inst.Kind == authprovider.BuiltinPasswordKind }

// loginKeyOf is the key the failures of a credential login are counted by.
func loginKeyOf(ctx context.Context, inst login.Instance, username string) loginfailure.Key {
	return loginfailure.CredentialKey(inst.Slug, username, clientIP(ctx))
}

// Login verifies the credential of the instance the slug names and answers the next step. The
// answer to a name that is no user, a wrong password and an instance that does not exist is the same.
func (f *Flow) Login(ctx context.Context, in login.Input) (login.Result, error) {
	const op = errcode.Create
	link, err := f.linkStep(ctx, in)
	if err != nil {
		return login.Result{}, err
	}
	if strings.ContainsRune(in.Slug, 0) {
		// The database holds no NUL character: such a slug names no instance.
		login.SpendPasswordCheck(in.Password)
		return login.Result{}, login.Unauthorized(op)
	}
	inst, found, err := f.d.Store.InstanceBySlug(ctx, in.Slug)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found || !f.usable(inst) {
		login.SpendPasswordCheck(in.Password)
		return login.Result{}, login.Unauthorized(op)
	}
	if strings.ContainsRune(in.Username, 0) {
		// The database holds no NUL character: such a name is no user.
		login.SpendPasswordCheck(in.Password)
		return login.Result{}, login.Unauthorized(op)
	}
	a := attempt{inst: inst, username: in.Username, key: loginKeyOf(ctx, inst, in.Username), link: link, password: in.Password}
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
	verdict, err := m.Authenticate(ctx, in.Username, in.Password)
	if err != nil {
		return login.Result{}, internal(op, fmt.Errorf("the credential method failed: %w", err))
	}
	return f.answered(ctx, a, verdict)
}

// answered goes on with the verdict of a credential method: a failure, a request for more input,
// an external identity, or the user the built-in password method verified.
func (f *Flow) answered(ctx context.Context, a attempt, verdict login.Verdict) (login.Result, error) {
	switch {
	case verdict.Failure != nil:
		return login.Result{}, f.credentialError(ctx, a, *verdict.Failure)
	case verdict.Input != nil:
		if a.link != nil {
			return login.Result{}, errcode.NewSystem(login.ErrorDomain, errcode.Create, errcode.InvalidInput).WithMsg("the login to link an external account takes a credential that asks for no more input")
		}
		return f.inputRequired(ctx, a, *verdict.Input)
	case verdict.External != nil:
		return f.external(ctx, a, *verdict.External)
	case !a.local():
		return login.Result{}, internal(errcode.Create, errors.New("a credential method of an external kind verified no identity"))
	}
	return f.verified(ctx, a, verdict.Subject, "")
}

// credentialError turns the error of a credential method into the answer of the login and counts
// the failure.
func (f *Flow) credentialError(ctx context.Context, a attempt, failure login.Failure) error {
	const op = errcode.Create
	switch failure.Class {
	case login.FailureInvalidCredentials:
		f.countFailure(ctx, a, login.HistoryInvalidCredentials, "")
		return login.Unauthorized(op)
	case login.FailureRejected:
		if !a.inst.Enabled && !f.isSuperadmin(ctx, a.username) {
			// The built-in password instance is disabled: only a superadmin gets past it, and
			// every other user is answered as a wrong password.
			f.countFailure(ctx, a, login.HistoryRejectedByPolicy, "the password login is disabled")
			return login.Unauthorized(op)
		}
		result := login.HistoryRejectedByPolicy
		if failure.Reason == login.ReasonUserInactive {
			result = login.HistoryUserInactive
		}
		f.history(ctx, a, result, failure.Reason)
		return errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	case login.FailureUnavailable:
		return errcode.NewSystem(login.ErrorDomain, op, errcode.BadGateway).WithMsg("the login method is unavailable").Wrap(failure.Err)
	}
	return internal(op, fmt.Errorf("the credential method failed (%s)", failure.Class))
}

// isSuperadmin reports whether the name is the name of a superadmin.
func (f *Flow) isSuperadmin(ctx context.Context, name string) bool {
	facts, known, err := f.d.Store.UserByName(ctx, name)
	if err != nil {
		slog.WarnContext(ctx, "read the user of a rejected login", "error", err)
		return false
	}
	return known && facts.IsSuperadmin
}

// countFailure counts a failed credential of the attempt and writes the history row of the user it
// names, when it names one.
func (f *Flow) countFailure(ctx context.Context, a attempt, result login.HistoryResult, reason string) {
	key := a.key
	var facts login.Facts
	var known bool
	if a.local() {
		var err error
		facts, known, err = f.d.Store.UserByName(ctx, a.username)
		if err != nil {
			slog.WarnContext(ctx, "read the user of a failed login", "error", err)
		}
	}
	if known {
		key = key.WithUser(facts.ID)
		if h := facts.PasswordHash; h != nil && login.BcryptCostTooHigh(*h) {
			slog.WarnContext(ctx, "the stored password of a user has a bcrypt cost above the supported range", "user_id", facts.ID)
		}
	}
	if err := f.d.Failures.Record(ctx, key); err != nil {
		slog.WarnContext(ctx, "count a failed login", "error", err)
	}
	if known {
		f.writeHistory(ctx, login.History{UserID: facts.ID, DomainID: facts.DomainID, Result: result, FailReason: reason, ClientIP: clientIPPtr(ctx)})
	}
}

// history writes a history row of the user the name of the attempt names, when it names one.
func (f *Flow) history(ctx context.Context, a attempt, result login.HistoryResult, reason string) {
	if !a.local() {
		return
	}
	facts, known, err := f.d.Store.UserByName(ctx, a.username)
	if err != nil {
		slog.WarnContext(ctx, "read the user of a login history row", "error", err)
		return
	}
	if known {
		f.writeHistory(ctx, login.History{UserID: facts.ID, DomainID: facts.DomainID, Result: result, FailReason: reason, ClientIP: clientIPPtr(ctx)})
	}
}

func (f *Flow) writeHistory(ctx context.Context, h login.History) {
	if err := f.d.Store.RecordHistory(ctx, h); err != nil {
		slog.WarnContext(ctx, "write a login history row", "error", err)
	}
}

// verified goes on after a credential of the built-in password method that verified: the user
// the subject names, the policy of the instance and the steps that follow.
//
// acr is the authentication context class the IdP reported, empty for a method that has none (the
// password): a class in the allow list of the instance skips the second factor. A login that
// logs in to link an external account (a.link) goes to its own second factor step, which is that
// of the instance of the external account.
func (f *Flow) verified(ctx context.Context, a attempt, subject, acr string) (login.Result, error) {
	const op = errcode.Create
	id, err := entity.ParseID[entity.UserKind](subject)
	if err != nil {
		return login.Result{}, internal(op, fmt.Errorf("the subject of the password login is not a user id: %w", err))
	}
	facts, found, err := f.d.Store.UserByID(ctx, id)
	if err != nil {
		return login.Result{}, internal(op, err)
	}
	if !found {
		return login.Result{}, login.Unauthorized(op)
	}
	if !a.inst.Enabled && !facts.IsSuperadmin {
		// The built-in password instance is disabled: only a superadmin logs in with it, and the
		// others are answered as a wrong password and counted.
		f.countFailure(ctx, a, login.HistoryRejectedByPolicy, "the password login is disabled")
		return login.Result{}, login.Unauthorized(op)
	}
	f.rehash(ctx, facts, a.password)
	return f.proceed(ctx, a, facts, acr)
}

// rehash replaces a stored value of v1 with the form v2 writes, once the password verified
// against it. The store keeps a value that changed since it was read. A failure does not fail
// the login: the next login tries again.
func (f *Flow) rehash(ctx context.Context, facts login.Facts, password string) {
	old := facts.PasswordHash
	if old == nil || !login.NeedsRehash(*old, password) || !login.VerifyPassword(*old, password, f.d.Bcrypt) {
		return
	}
	hash, err := f.d.Hasher.Hash(password)
	if err != nil {
		slog.WarnContext(ctx, "hash the password of a login again", "error", err)
		return
	}
	if err := f.d.Store.RehashPassword(ctx, login.Rehash{User: facts.ID, Old: *old, New: hash}); err != nil {
		slog.WarnContext(ctx, "store the new hash of the password of a login", "error", err)
	}
}

// proceed goes on with a user whose credential verified: the rule of who logs in, the second
// factor and the step that follows. acr is the class the IdP reported, empty for none.
func (f *Flow) proceed(ctx context.Context, a attempt, facts login.Facts, acr string) (login.Result, error) {
	const op = errcode.Create
	if !facts.MayLogin() {
		f.writeHistory(ctx, login.History{UserID: facts.ID, DomainID: facts.DomainID, Result: login.HistoryUserInactive, ClientIP: clientIPPtr(ctx)})
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	}
	if err := f.d.Failures.Clear(ctx, a.key); err != nil {
		slog.WarnContext(ctx, "clear the failure count of a login", "error", err)
	}
	if a.link != nil {
		return f.askLinkConfirmation(ctx, facts, *a.link)
	}
	p := pending{op: op, inst: a.inst, facts: facts, startHash: a.startHash, external: a.session, redirect: a.redirect}
	switch facts.SecondFactor(a.inst, acr) {
	case login.SecondFactorVerify:
		return f.secondFactorStep(ctx, p, login.StatusSecondFactorRequired)
	case login.SecondFactorEnroll:
		return f.secondFactorStep(ctx, p, login.StatusSecondFactorSetup)
	case login.SecondFactorNone:
	}
	return f.advance(ctx, p)
}

// pending is a login whose credential verified and that is on its way to the session.
type pending struct {
	op    errcode.Operation
	inst  login.Instance
	facts login.Facts
	// startHash is the hash of the login-start cookie of the browser. Nil for the first request of
	// a login, which issues the cookie.
	startHash   []byte
	newPassword *string
	endSessions []entity.LoginSessionID
	// selfService marks a request of a user on its own TOTP key, which is no login: its failures
	// are counted and blocked, and no login_history row is written.
	selfService bool
	// input is the step of StatusInputRequired: no user is known yet, and the challenge keeps
	// what the method needs to go on.
	input *inputStep
	// external is what the IdP gave a redirect login: its session keeps it.
	external login.ExternalSession
	// redirect is true for a login that came back from the IdP.
	redirect bool
	// link is the external account a link_required step waits to link.
	link *login.PendingLink
}

// inputStep is what the challenge of StatusInputRequired keeps.
type inputStep struct {
	carry  []byte
	prompt string
	fields []login.InputField
}

// advance takes a login one step: a step that asks the user, or the session.
func (f *Flow) advance(ctx context.Context, p pending) (login.Result, error) {
	if p.facts.NoLoginAllowed() {
		return login.Result{}, f.noLoginAllowed(ctx, p)
	}
	if p.facts.Next() == login.NextPasswordChange && p.newPassword == nil {
		return f.stepResult(ctx, p, stepSpec{status: login.StatusPasswordChangeRequired})
	}
	now := f.now()
	session, err := login.NewSecret(f.d.Rand)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	c := login.Completion{
		UserID: p.facts.ID, ProviderID: p.inst.ID, Now: now,
		SessionTokenHash: session.Hash, SessionExpiresAt: now.Add(f.d.Options.SessionLifetime),
		ClientIP: clientIPPtr(ctx), EndSessionIDs: p.endSessions, External: p.external,
	}
	if p.newPassword != nil {
		hash, err := f.d.Hasher.Hash(*p.newPassword)
		if err != nil {
			return login.Result{}, internal(p.op, fmt.Errorf("hash the new password: %w", err))
		}
		c.NewPasswordHash = &hash
	}
	done, err := f.d.Store.Complete(ctx, c)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	if done.UserGone {
		return login.Result{}, login.Unauthorized(p.op)
	}
	if done.NoLoginAllowed {
		return login.Result{}, f.noLoginAllowed(ctx, p)
	}
	if !done.Created {
		return f.stepResult(ctx, p, stepSpec{status: login.StatusSessionLimit, sessions: done.Sessions})
	}
	return login.Result{
		Step:    login.Step{Status: login.StatusAuthenticated},
		Session: &login.Cookie{Value: session.Value, Expires: c.SessionExpiresAt},
	}, nil
}

// noLoginAllowed is the answer to a user whose limit of concurrent logins is 0: no session can be
// ended to make room, so the login is refused with a Conflict, as in main.
func (f *Flow) noLoginAllowed(ctx context.Context, p pending) error {
	f.writeHistory(ctx, login.History{
		UserID: p.facts.ID, DomainID: p.facts.DomainID, Result: login.HistoryRejectedByPolicy,
		FailReason: "the limit of concurrent logins is 0", ClientIP: clientIPPtr(ctx),
	})
	if p.redirect {
		// The callback answers 403 for a login that is refused: the contract declares no 409.
		return errcode.NewSystem(login.ErrorDomain, p.op, errcode.Forbidden).WithMsg("the user may not have a login session: the limit of concurrent logins is 0")
	}
	return errcode.NewSystem(login.ErrorDomain, p.op, errcode.Conflict).WithMsg("the user may not have a login session: the limit of concurrent logins is 0")
}

// stepSpec is the step a challenge is issued for: its status, the sessions a session_limit step
// lists, and what the step keeps for the next request (carry).
type stepSpec struct {
	status   login.Status
	sessions []login.SessionSummary
	carry    []byte
}

// stepResult issues a challenge for the step and answers it. The first request of a login also
// issues the login-start cookie that binds the challenge to the browser.
func (f *Flow) stepResult(ctx context.Context, p pending, st stepSpec) (login.Result, error) {
	now := f.now()
	challenge, err := login.NewSecret(f.d.Rand)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	startHash := p.startHash
	var start *login.Cookie
	if startHash == nil {
		secret, err := login.NewSecret(f.d.Rand)
		if err != nil {
			return login.Result{}, internal(p.op, err)
		}
		startHash = secret.Hash
		start = &login.Cookie{Value: secret.Value, Expires: now.Add(f.d.Options.StartCookieTTL)}
	}
	expires := now.Add(f.d.Options.ChallengeTTL)
	nc := login.NewChallenge{
		TokenHash: challenge.Hash, StartCookieHash: startHash, ProviderID: p.inst.ID, Status: st.status, Carry: st.carry,
		CreatedAt: now, ExpiresAt: expires, External: p.external, Link: p.link,
	}
	step := login.Step{Status: st.status, Challenge: challenge.Value, ExpiresAt: &expires, Sessions: st.sessions, Link: linkOf(p.link)}
	switch {
	case p.input != nil:
		nc.Carry = p.input.carry
		step.Prompt, step.Fields = p.input.prompt, p.input.fields
	case p.facts.ID != (entity.UserID{}):
		// The first link_required step has no account bound yet.
		user := p.facts.ID
		nc.UserID = &user
	}
	if err := f.d.Store.IssueChallenge(ctx, nc); err != nil {
		return login.Result{}, internal(p.op, err)
	}
	return login.Result{Step: step, Start: start}, nil
}
