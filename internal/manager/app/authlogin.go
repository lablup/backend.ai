package app

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
)

// loginForms maps the form of a plugin to that of the login. Open refuses any other form.
func loginForms(f authplugin.Form) (login.Form, bool) {
	switch f {
	case authplugin.FormCredential:
		return login.FormCredential, true
	case authplugin.FormRedirect:
		return login.FormRedirect, true
	case authplugin.FormRequest:
		return login.FormRequest, true
	}
	return "", false
}

// loginMethods is login.Methods over the registry of the login method kinds: it configures the
// plugin of an instance and tells its failures as the values login.Failure.
type loginMethods struct {
	registry *authplugin.Registry
	env      authplugin.Env
	// cache keeps an opened method for each instance, so the state of a plugin (the discovery
	// document, the keys, the logout tokens seen) outlives a request. Nil opens a method each call.
	cache *methodCache
}

// methodCache holds the opened method of each instance with the fingerprint of the configuration
// it was opened from. An instance whose settings or secret changed is opened again. It has one
// entry per instance that was opened: the instances are a few rows an operator adds, and the entry
// of a deleted instance stays until the process restarts.
type methodCache struct {
	mu      sync.Mutex
	methods map[entity.AuthProviderID]cachedMethod
}

type cachedMethod struct {
	fingerprint [sha256.Size]byte
	method      login.Method
}

func newMethodCache() *methodCache {
	return &methodCache{methods: map[entity.AuthProviderID]cachedMethod{}}
}

// fingerprintOf is the hash of what the method is configured from.
func fingerprintOf(inst login.Instance) [sha256.Size]byte {
	h := sha256.New()
	for _, part := range [][]byte{[]byte(inst.Kind), []byte(inst.Slug), inst.Settings.JSON(), inst.Secret} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(part)))
		h.Write(n[:])
		h.Write(part)
	}
	var out [sha256.Size]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Enabled reports whether the kind is registered and enabled.
func (m loginMethods) Enabled(kind string) bool {
	return m.registry.Enabled(entityext.Name(kind))
}

// Open returns the method of the instance: the one opened before when its configuration is
// unchanged, else a new one.
func (m loginMethods) Open(inst login.Instance) (login.Method, error) {
	if m.cache == nil {
		return m.open(inst)
	}
	fp := fingerprintOf(inst)
	m.cache.mu.Lock()
	defer m.cache.mu.Unlock()
	if c, ok := m.cache.methods[inst.ID]; ok && c.fingerprint == fp {
		return c.method, nil
	}
	method, err := m.open(inst)
	if err != nil {
		return nil, err
	}
	m.cache.methods[inst.ID] = cachedMethod{fingerprint: fp, method: method}
	return method, nil
}

// open configures the plugin of the instance.
func (m loginMethods) open(inst login.Instance) (login.Method, error) {
	ext, ok := m.registry.Get(entityext.Name(inst.Kind))
	if !ok {
		return nil, fmt.Errorf("the kind %q of the instance %q is not registered", inst.Kind, inst.Slug)
	}
	method, err := ext.Spec.Provider.Configure(m.env, authplugin.Config{Slug: inst.Slug, Settings: inst.Settings, Secret: inst.Secret})
	if err != nil {
		return nil, err
	}
	form, err := authplugin.FormOf(method)
	if err != nil {
		return nil, err
	}
	known, ok := loginForms(form)
	if !ok {
		return nil, fmt.Errorf("the method of the instance %q has the form %q, which the login does not know", inst.Slug, form)
	}
	base := loginMethod{method: method, form: known, builtin: inst.Kind == authprovider.BuiltinPasswordKind}
	rm, ok := method.(authplugin.RedirectMethod)
	if !ok {
		return base, nil
	}
	redirect := redirectMethod{loginMethod: base, redirect: rm}
	logout, hasLogout := method.(authplugin.Logouter)
	back, hasBack := method.(authplugin.BackchannelLogouter)
	switch {
	case hasLogout && hasBack:
		return redirectBoth{redirectMethod: redirect, logouter: logouter{logout}, backchannel: backchannel{back}}, nil
	case hasLogout:
		return redirectLogout{redirectMethod: redirect, logouter: logouter{logout}}, nil
	case hasBack:
		return redirectBackchannel{redirectMethod: redirect, backchannel: backchannel{back}}, nil
	}
	return redirect, nil
}

type loginMethod struct {
	method authplugin.Method
	form   login.Form
	// builtin is true for the kind password: its subject is the id of the user. The subject of any
	// other kind is the account at the IdP.
	builtin bool
}

func (m loginMethod) Form() login.Form { return m.form }

// Authenticate calls the credential method and classifies its error.
func (m loginMethod) Authenticate(ctx context.Context, username, plain string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Authenticate(ctx, authplugin.Credential{Username: username, Password: plain})
	return m.verdict(assertion, err)
}

// Continue calls the credential method with the input it asked for.
func (m loginMethod) Continue(ctx context.Context, carry []byte, inputs map[string]string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Continue(ctx, authplugin.Continuation{Carry: carry, Inputs: inputs})
	return m.verdict(assertion, err)
}

// verdict turns the result of a credential method into the verdict of the login.
func (m loginMethod) verdict(assertion authplugin.Assertion, err error) (login.Verdict, error) {
	if err == nil {
		if m.builtin {
			return login.Verdict{Subject: assertion.Subject}, nil
		}
		if err := assertion.Validate(); err != nil {
			return login.Verdict{}, err
		}
		return login.Verdict{External: externalOf(assertion)}, nil
	}
	if need, ok := authclassify.AsInputRequired(err); ok {
		return login.Verdict{Input: inputRequestOf(need)}, nil
	}
	failure, err := failureOf(err)
	return login.Verdict{Failure: failure}, err
}

// failureOf tells the error of a plugin: the failures a login answers (a credential that does
// not verify, a rejected account, a method that cannot be reached) are a Failure, and any other
// error is an error of the server.
func failureOf(err error) (*login.Failure, error) {
	switch class := authclassify.Classify(err); class {
	case authclassify.ClassInvalidCredentials:
		return &login.Failure{Class: login.FailureInvalidCredentials}, nil
	case authclassify.ClassRejected:
		failure := &login.Failure{Class: login.FailureRejected}
		if rej, ok := authclassify.AsRejected(err); ok {
			failure.Reason = rej.Reason
			if rej.Reason == password.ReasonUserInactive {
				failure.Reason = login.ReasonUserInactive
			}
		}
		return failure, nil
	case authclassify.ClassUnavailable:
		return &login.Failure{Class: login.FailureUnavailable, Err: err}, nil
	case authclassify.ClassInputRequired, authclassify.ClassRevoked, authclassify.ClassUndecided, authclassify.ClassOther:
		return nil, fmt.Errorf("the login method failed (%s): %w", class, err)
	}
	return nil, err
}

func externalOf(a authplugin.Assertion) *login.External {
	return &login.External{
		Issuer: a.Issuer, Subject: a.Subject, Claims: a.Claims, RefreshToken: a.RefreshToken, ACR: a.ACR,
		Profile: login.ExternalProfile{Username: a.Profile.Username, Email: a.Profile.Email, EmailVerified: a.Profile.EmailVerified, FullName: a.Profile.FullName},
	}
}

func inputRequestOf(need *authplugin.InputRequired) *login.InputRequest {
	out := &login.InputRequest{Prompt: need.Prompt, Carry: need.Carry, Fields: make([]login.InputField, len(need.Fields))}
	for i, f := range need.Fields {
		out.Fields[i] = login.InputField{Name: f.Name, Label: f.Label, Secret: f.Secret}
	}
	return out
}

// identityResolver is loginservice.Identities over the user identity store: it tells the
// rejections of the instance as values.
type identityResolver struct {
	store useridentity.Resolver
}

// Resolve links the identity to a user.
func (r identityResolver) Resolve(ctx context.Context, provider entity.AuthProviderID, ext login.External) (login.Resolved, error) {
	res, err := r.store.Resolve(ctx, useridentity.ResolveInput{Provider: provider, Identity: identityOf(ext)})
	if err == nil {
		if res.Kind == useridentity.KindLinkRequired {
			return login.Resolved{Kind: login.ResolvedLinkRequired}, nil
		}
		return login.Resolved{Kind: login.ResolvedUser, UserID: res.UserID, Linked: res.Kind == useridentity.KindLinked}, nil
	}
	var userErr *useridentity.UserError
	switch {
	case errors.Is(err, useridentity.ErrDenied), errors.Is(err, useridentity.ErrConflict), errors.Is(err, useridentity.ErrInvalidIdentity):
		// The answer tells nothing of the account, so the reason of this refusal is logged.
		if errors.Is(err, useridentity.ErrOwnershipUnverified) && errors.As(err, &userErr) {
			slog.WarnContext(ctx, "refuse a link by email", "auth_provider_id", provider.UUID(), "user_id", userErr.UserID.UUID(), "error", err)
		}
		// An identity that names no account is a failed login, counted as one.
		return login.Resolved{Kind: login.ResolvedDenied}, nil
	case errors.As(err, &userErr) && errors.Is(err, useridentity.ErrApprovalPending):
		return login.Resolved{Kind: login.ResolvedApprovalPending, UserID: userErr.UserID}, nil
	case errors.As(err, &userErr) && errors.Is(err, useridentity.ErrInactive):
		return login.Resolved{Kind: login.ResolvedInactive, UserID: userErr.UserID}, nil
	}
	return login.Resolved{}, err
}

// Link links the identity to the user that logged in to its existing account again.
func (r identityResolver) Link(ctx context.Context, provider entity.AuthProviderID, ext login.External, user entity.UserID) (login.Resolved, error) {
	_, err := r.store.Link(ctx, useridentity.LinkInput{Provider: provider, Identity: identityOf(ext), User: user})
	if err == nil {
		return login.Resolved{Kind: login.ResolvedUser, UserID: user}, nil
	}
	if errors.Is(err, useridentity.ErrDenied) || errors.Is(err, useridentity.ErrConflict) || errors.Is(err, useridentity.ErrInvalidIdentity) {
		return login.Resolved{Kind: login.ResolvedDenied}, nil
	}
	return login.Resolved{}, err
}

func identityOf(ext login.External) useridentity.Identity {
	return useridentity.Identity{
		Issuer: ext.Issuer, Subject: ext.Subject, Claims: ext.Claims, RefreshToken: ext.RefreshToken,
		Profile: useridentity.Profile{Username: ext.Profile.Username, Email: ext.Profile.Email, EmailVerified: ext.Profile.EmailVerified, FullName: ext.Profile.FullName},
	}
}
