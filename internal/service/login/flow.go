package loginservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
)

// Deps are what the app builds once and gives the login.
type Deps struct {
	Store    Store
	Failures Failures
	// Registry holds the login method kinds. The kind password is registered in it.
	Registry *authplugin.Registry
	// Env is what a login method plugin reaches outside itself. Its Rand and Clock are the
	// source of the secrets and the clock of the login too.
	Env authplugin.Env
	// Hasher makes the hash of a new password.
	Hasher user.PasswordHasher
	// Identities resolves the external identity of a method that redirects to an IdP. Those
	// kinds answer 501 until their plugins land, so no step reads it yet.
	Identities useridentity.Resolver
	Options    login.Options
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
	case d.Registry == nil:
		return nil, errors.New("login flow: Registry is required")
	case d.Hasher == nil:
		return nil, errors.New("login flow: Hasher is required")
	}
	if err := d.Env.Validate(); err != nil {
		return nil, fmt.Errorf("login flow: %w", err)
	}
	if err := d.Options.Validate(); err != nil {
		return nil, fmt.Errorf("login flow: %w", err)
	}
	return &Flow{d: d}, nil
}

func (f *Flow) now() time.Time { return f.d.Env.Clock.Now() }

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
	if !f.d.Registry.Enabled(entityext.Name(inst.Kind)) {
		return false
	}
	return inst.Enabled || authprovider.IsBuiltin(inst.Slug)
}

// method makes the method of an instance from its kind.
func (f *Flow) method(inst login.Instance) (authplugin.Method, error) {
	ext, ok := f.d.Registry.Get(entityext.Name(inst.Kind))
	if !ok {
		return nil, fmt.Errorf("the kind %q of the instance %q is not registered", inst.Kind, inst.Slug)
	}
	return ext.Spec.Provider.Configure(f.d.Env, authplugin.Config{Slug: inst.Slug, Settings: inst.Settings})
}

// attempt is one credential login: what its failures are counted by.
type attempt struct {
	inst     login.Instance
	username string
	key      loginfailure.Key
}

// Login verifies the credential of the instance the slug names and answers the next step. The
// answer to a name that is no user, a wrong password and an instance that does not exist is the same.
func (f *Flow) Login(ctx context.Context, in login.Input) (login.Result, error) {
	const op = errcode.Create
	if in.Challenge != "" {
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("this login takes no challenge")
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
	if inst.Kind != authprovider.BuiltinPasswordKind {
		return login.Result{}, notImplemented(op, "the login method of this kind is not available yet")
	}
	a := attempt{inst: inst, username: in.Username, key: loginfailure.CredentialKey(inst.Slug, in.Username, clientIP(ctx))}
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
	cm, ok := m.(authplugin.CredentialMethod)
	if !ok {
		return login.Result{}, internal(op, errors.New("the method of the instance is not a credential method"))
	}
	assertion, err := cm.Authenticate(ctx, authplugin.Credential{Username: in.Username, Password: in.Password})
	if err != nil {
		return login.Result{}, f.credentialError(ctx, a, err)
	}
	return f.verified(ctx, a, assertion)
}

// credentialError turns the error of a credential method into the answer of the login and counts
// the failure.
func (f *Flow) credentialError(ctx context.Context, a attempt, err error) error {
	const op = errcode.Create
	switch class := classify.Classify(err); class {
	case classify.ClassInvalidCredentials:
		f.countFailure(ctx, a, login.HistoryInvalidCredentials, "")
		return login.Unauthorized(op)
	case classify.ClassRejected:
		if !a.inst.Enabled && !f.isSuperadmin(ctx, a.username) {
			// The built-in password instance is disabled: only a superadmin gets past it, and
			// every other user is answered as a wrong password.
			f.countFailure(ctx, a, login.HistoryRejectedByPolicy, "the password login is disabled")
			return login.Unauthorized(op)
		}
		result := login.HistoryRejectedByPolicy
		reason := ""
		if rej, ok := classify.AsRejected(err); ok {
			reason = rej.Reason
			if rej.Reason == ReasonUserInactive {
				result = login.HistoryUserInactive
			}
		}
		f.history(ctx, a, result, reason)
		return errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	case classify.ClassUnavailable:
		return errcode.NewSystem(login.ErrorDomain, op, errcode.BadGateway).WithMsg("the login method is unavailable").Wrap(err)
	case classify.ClassInputRequired, classify.ClassRevoked, classify.ClassUndecided, classify.ClassOther:
		return internal(op, fmt.Errorf("the credential method failed (%s): %w", class, err))
	}
	return internal(op, err)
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
	facts, known, err := f.d.Store.UserByName(ctx, a.username)
	if err != nil {
		slog.WarnContext(ctx, "read the user of a failed login", "error", err)
	}
	if known {
		key = key.WithUser(facts.ID)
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

// verified goes on after a credential that verified: the policy of the instance, the second
// factor and the step that follows.
func (f *Flow) verified(ctx context.Context, a attempt, assertion authplugin.Assertion) (login.Result, error) {
	const op = errcode.Create
	id, err := entity.ParseID[entity.UserKind](assertion.Subject)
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
	if !facts.Active {
		f.writeHistory(ctx, login.History{UserID: facts.ID, DomainID: facts.DomainID, Result: login.HistoryUserInactive, ClientIP: clientIPPtr(ctx)})
		return login.Result{}, errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	}
	if facts.NeedsSecondFactor(a.inst.RequireSecondFactor) {
		return login.Result{}, notImplemented(op, "the second factor of the login is not available yet")
	}
	if err := f.d.Failures.Clear(ctx, a.key); err != nil {
		slog.WarnContext(ctx, "clear the failure count of a login", "error", err)
	}
	return f.advance(ctx, pending{op: op, inst: a.inst, facts: facts})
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
}

// advance takes a login one step: a step that asks the user, or the session.
func (f *Flow) advance(ctx context.Context, p pending) (login.Result, error) {
	if p.facts.Next() == login.NextPasswordChange && p.newPassword == nil {
		return f.stepResult(ctx, p, login.StatusPasswordChangeRequired, nil)
	}
	now := f.now()
	session, err := login.NewSecret(f.d.Env.Rand)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	c := login.Completion{
		UserID: p.facts.ID, ProviderID: p.inst.ID, Now: now,
		SessionTokenHash: session.Hash, SessionExpiresAt: now.Add(f.d.Options.SessionLifetime),
		ClientIP: clientIPPtr(ctx), EndSessionIDs: p.endSessions,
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
	if !done.Created {
		return f.stepResult(ctx, p, login.StatusSessionLimit, done.Sessions)
	}
	return login.Result{
		Step:    login.Step{Status: login.StatusAuthenticated},
		Session: &login.Cookie{Value: session.Value, Expires: c.SessionExpiresAt},
	}, nil
}

// stepResult issues a challenge for the step and answers it. The first request of a login also
// issues the login-start cookie that binds the challenge to the browser.
func (f *Flow) stepResult(ctx context.Context, p pending, status login.Status, sessions []login.SessionSummary) (login.Result, error) {
	now := f.now()
	challenge, err := login.NewSecret(f.d.Env.Rand)
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	startHash := p.startHash
	var start *login.Cookie
	if startHash == nil {
		secret, err := login.NewSecret(f.d.Env.Rand)
		if err != nil {
			return login.Result{}, internal(p.op, err)
		}
		startHash = secret.Hash
		start = &login.Cookie{Value: secret.Value, Expires: now.Add(f.d.Options.StartCookieTTL)}
	}
	expires := now.Add(f.d.Options.ChallengeTTL)
	err = f.d.Store.IssueChallenge(ctx, login.NewChallenge{
		TokenHash: challenge.Hash, StartCookieHash: startHash, ProviderID: p.inst.ID, UserID: p.facts.ID, Status: status, CreatedAt: now, ExpiresAt: expires,
	})
	if err != nil {
		return login.Result{}, internal(p.op, err)
	}
	return login.Result{
		Step:  login.Step{Status: status, Challenge: challenge.Value, ExpiresAt: &expires, Sessions: sessions},
		Start: start,
	}, nil
}
