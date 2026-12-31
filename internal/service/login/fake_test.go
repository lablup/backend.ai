package loginservice_test

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	loginservice "github.com/lablup/backend.ai/internal/service/login"
)

// hashOf makes a stored password with one round, so the tests do not pay for the real work.
func hashOf(t testing.TB, plain string) string {
	t.Helper()
	salt := []byte("salt")
	key, err := pbkdf2.Key(sha256.New, plain, salt, 1, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	return "pbkdf2_sha256$1$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(key)
}

type fakeHasher struct{ t testing.TB }

func (h fakeHasher) Hash(plain string) (string, error) { return hashOf(h.t, plain), nil }

type user struct {
	name  string
	facts login.Facts
}

type session struct {
	provider entity.AuthProviderID
	external login.ExternalSession
	id       entity.LoginSessionID
	user     entity.UserID
	hash     string
	expires  time.Time
	active   bool
}

// fakeStore keeps the rows of the login in memory.
type fakeStore struct {
	mu         sync.Mutex
	instances  []login.Instance
	users      []user
	challenges map[string]challengeRow
	sessions   []*session
	history    []login.History
	now        func() time.Time
	redirects  map[string]redirectRow
	// identities maps (provider, issuer, subject) to the user of the link.
	identities map[string]entity.UserID
	// reauthLink holds the ids of the instances that have the policy reauth_link.
	reauthLink map[string]bool
	// revokeErr is the error the next RevokeExternalSessions returns, once.
	revokeErr error
	// userGone makes Complete answer that the user no longer exists.
	userGone bool
	// totp is the TOTP state of the users that have a key.
	totp map[entity.UserID]*login.TOTPState
	// rehashErr is the error RehashPassword returns when set.
	rehashErr error
	// totpErr is the error ChangeTOTP returns when set: a failure to write.
	totpErr error
	// noRead holds the users that have no READ of themselves.
	noRead map[entity.UserID]bool
	// ownReads counts the reads OwnUserByID passed, totpWrites the calls of BeginTOTP and
	// ChangeTOTP.
	ownReads, totpWrites int
}

type redirectRow struct {
	start   string
	state   login.RedirectState
	expires time.Time
}

type challengeRow struct {
	start   string
	c       login.Challenge
	expires time.Time
}

func newFakeStore(now func() time.Time) *fakeStore {
	return &fakeStore{challenges: map[string]challengeRow{}, redirects: map[string]redirectRow{}, identities: map[string]entity.UserID{}, reauthLink: map[string]bool{}, totp: map[entity.UserID]*login.TOTPState{}, now: now}
}

func (s *fakeStore) Instances(context.Context) ([]login.Instance, error) {
	var out []login.Instance
	for _, i := range s.instances {
		if i.Enabled {
			out = append(out, i)
		}
	}
	return out, nil
}

func (s *fakeStore) InstanceBySlug(_ context.Context, slug string) (login.Instance, bool, error) {
	for _, i := range s.instances {
		if i.Slug == slug {
			return i, true, nil
		}
	}
	return login.Instance{}, false, nil
}

func (s *fakeStore) InstanceByID(_ context.Context, id entity.AuthProviderID) (login.Instance, bool, error) {
	for _, i := range s.instances {
		if i.ID == id {
			return i, true, nil
		}
	}
	return login.Instance{}, false, nil
}

func (s *fakeStore) UserByName(_ context.Context, name string) (login.Facts, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.name == name {
			return u.facts, true, nil
		}
	}
	return login.Facts{}, false, nil
}

func (s *fakeStore) UserByID(_ context.Context, id entity.UserID) (login.Facts, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.userFacts(id)
}

// OwnUserByID decides as the store does: the acting user itself or a superadmin, with the READ of
// itself.
func (s *fakeStore) OwnUserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error) {
	if err := ownRead(ctx, id, s.noRead); err != nil {
		return login.Facts{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownReads++
	return s.userFacts(id)
}

// ownRead is the decision of the READ of a user for itself, wrapped as a store wraps it.
func ownRead(ctx context.Context, id entity.UserID, noRead map[entity.UserID]bool) error {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return fmt.Errorf("fake store: %w", errcode.NewSystem(login.ErrorDomain, errcode.Read, errcode.Unauthorized))
	}
	if noRead[id] || (u.ID != id && u.Role != rbac.Superadmin) {
		return fmt.Errorf("fake store: %w", errcode.NewEntity(entity.UserKind{}.Type(), errcode.Read, errcode.Forbidden))
	}
	return nil
}

func (s *fakeStore) userFacts(id entity.UserID) (login.Facts, bool, error) {
	for _, u := range s.users {
		if u.facts.ID == id {
			return u.facts, true, nil
		}
	}
	return login.Facts{}, false, nil
}

func (s *fakeStore) IssueChallenge(_ context.Context, c login.NewChallenge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, row := range s.challenges {
		if row.start == string(c.StartCookieHash) {
			delete(s.challenges, k)
		}
	}
	s.challenges[string(c.TokenHash)] = challengeRow{
		start: string(c.StartCookieHash), expires: c.ExpiresAt,
		c: login.Challenge{Status: c.Status, ProviderID: c.ProviderID, UserID: c.UserID, Carry: c.Carry, External: c.External, Link: c.Link},
	}
	return nil
}

func (s *fakeStore) find(ref login.ChallengeRef, now time.Time) (challengeRow, bool) {
	row, ok := s.challenges[string(ref.TokenHash)]
	if !ok || row.start != string(ref.StartCookieHash) || !row.expires.After(now) {
		return challengeRow{}, false
	}
	return row, true
}

func (s *fakeStore) PeekChallenge(_ context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.find(ref, now)
	return row.c, ok, nil
}

func (s *fakeStore) ConsumeChallenge(_ context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.find(ref, now)
	if ok {
		delete(s.challenges, string(ref.TokenHash))
	}
	return row.c, ok, nil
}

func (s *fakeStore) ReissueChallenge(_ context.Context, r login.Reissue, now time.Time) (login.Challenge, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, row := range s.challenges {
		if row.start == string(r.StartCookieHash) && row.expires.After(now) {
			delete(s.challenges, k)
			row.expires = r.ExpiresAt
			s.challenges[string(r.NewTokenHash)] = row
			return row.c, true, nil
		}
	}
	return login.Challenge{}, false, nil
}

func (s *fakeStore) activeOf(user entity.UserID, now time.Time) []*session {
	var out []*session
	for _, ss := range s.sessions {
		if ss.user == user && ss.active && ss.expires.After(now) {
			out = append(out, ss)
		}
	}
	return out
}

func (s *fakeStore) Complete(_ context.Context, c login.Completion) (login.Completed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userGone {
		return login.Completed{UserGone: true}, nil
	}
	var facts *login.Facts
	for i := range s.users {
		if s.users[i].facts.ID == c.UserID {
			facts = &s.users[i].facts
		}
	}
	if c.NewPasswordHash != nil {
		facts.PasswordHash, facts.NeedPasswordChange = c.NewPasswordHash, false
		for _, ss := range s.sessions {
			if ss.user == c.UserID {
				ss.active = false
			}
		}
	}
	for _, id := range c.EndSessionIDs {
		for _, ss := range s.sessions {
			if ss.id == id && ss.user == c.UserID {
				ss.active = false
			}
		}
	}
	active := s.activeOf(c.UserID, c.Now)
	if facts.AtLimit(len(active)) {
		var out []login.SessionSummary
		for _, ss := range active {
			out = append(out, login.SessionSummary{ID: ss.id})
		}
		return login.Completed{Sessions: out}, nil
	}
	s.sessions = append(s.sessions, &session{
		id: entity.NewFieldID[entity.LoginSessionKind](uuid.Must(uuid.NewV7())), user: c.UserID, hash: string(c.SessionTokenHash), expires: c.SessionExpiresAt, active: true,
		provider: c.ProviderID, external: c.External,
	})
	return login.Completed{Created: true}, nil
}

func (s *fakeStore) ActiveSessions(_ context.Context, user entity.UserID, now time.Time) ([]login.SessionSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []login.SessionSummary
	for _, ss := range s.activeOf(user, now) {
		out = append(out, login.SessionSummary{ID: ss.id})
	}
	return out, nil
}

func (s *fakeStore) RevokeSession(_ context.Context, hash []byte, _ *netip.Addr, now time.Time) (login.RevokedSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.sessions {
		if ss.hash == string(hash) && ss.active && ss.expires.After(now) {
			ss.active = false
			p := ss.provider
			return login.RevokedSession{Found: true, ProviderID: &p, ExternalSession: ss.external}, nil
		}
	}
	return login.RevokedSession{}, nil
}

// revoked tells whether the session of the cookie value is revoked.
func (s *fakeStore) revoked(value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash, ok := login.HashSecret(value)
	if !ok {
		return false
	}
	for _, ss := range s.sessions {
		if ss.hash == string(hash) {
			return !ss.active
		}
	}
	return false
}

func (s *fakeStore) IssueRedirect(_ context.Context, r login.NewRedirect) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.redirects[string(r.StateHash)] = redirectRow{start: string(r.StartCookieHash), state: login.RedirectState{ProviderID: r.ProviderID, Carry: r.Carry}, expires: r.ExpiresAt}
	return nil
}

func (s *fakeStore) ConsumeRedirect(_ context.Context, ref login.ChallengeRef, now time.Time) (login.RedirectState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.redirects[string(ref.TokenHash)]
	if !ok || row.start != string(ref.StartCookieHash) || !row.expires.After(now) {
		return login.RedirectState{}, false, nil
	}
	delete(s.redirects, string(ref.TokenHash))
	return row.state, true, nil
}

func (s *fakeStore) RevokeExternalSessions(_ context.Context, e login.ExternalLogout) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.revokeErr; err != nil {
		s.revokeErr = nil
		return 0, err
	}
	n := 0
	for _, ss := range s.sessions {
		if !ss.active || ss.provider != e.ProviderID {
			continue
		}
		if e.Subject != "" && s.identities[e.ProviderID.String()+"|"+e.Issuer+"|"+e.Subject] != ss.user {
			continue
		}
		if e.SessionRef != "" && ss.external.SessionRef != e.SessionRef {
			continue
		}
		ss.active = false
		n++
	}
	return n, nil
}

// applyTOTP is the write of the store: the rule of the domain over the state of the user.
func (s *fakeStore) applyTOTP(v login.TOTPVerification) login.TOTPVerdict {
	state := s.totp[v.User]
	if state == nil {
		state = &login.TOTPState{}
	}
	verdict, change := v.Decide(*state)
	if verdict != login.TOTPAccepted {
		return verdict
	}
	switch change.Mode {
	case login.TOTPCheck:
		state.LastStep = &change.Step
	case login.TOTPEnroll:
		state.Key, state.Activated, state.LastStep = change.Key, true, &change.Step
	case login.TOTPActivate:
		state.Activated, state.LastStep = true, &change.Step
	case login.TOTPDisable:
		state = &login.TOTPState{}
	}
	s.totp[v.User] = state
	for i := range s.users {
		if s.users[i].facts.ID == v.User {
			s.users[i].facts.TOTPActivated = state.Activated
		}
	}
	return verdict
}

func (s *fakeStore) VerifyLoginTOTP(_ context.Context, v login.TOTPVerification) (login.TOTPVerdict, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyTOTP(v), nil
}

// denyActingAs is the refusal of the store for a request that acts as another user.
func denyActingAs(ctx context.Context) error {
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID {
		return errcode.NewSystem(login.ErrorDomain, errcode.Update, errcode.Forbidden)
	}
	return nil
}

func (s *fakeStore) BeginTOTP(ctx context.Context, b login.TOTPBegin) (login.TOTPVerdict, error) {
	s.totpWrites++
	if err := denyActingAs(ctx); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := login.TOTPState{}
	if have := s.totp[b.User]; have != nil {
		state = *have
	}
	for _, u := range s.users {
		if u.facts.ID == b.User {
			state.PasswordHash = u.facts.PasswordHash
		}
	}
	if verdict := b.Decide(state); verdict != login.TOTPAccepted {
		return verdict, nil
	}
	s.totp[b.User] = &login.TOTPState{Key: b.Key}
	return login.TOTPAccepted, nil
}

func (s *fakeStore) ChangeTOTP(ctx context.Context, v login.TOTPVerification) (login.TOTPVerdict, error) {
	s.totpWrites++
	if err := denyActingAs(ctx); err != nil {
		return "", err
	}
	if s.totpErr != nil {
		return "", s.totpErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyTOTP(v), nil
}

func (s *fakeStore) RehashPassword(_ context.Context, r login.Rehash) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rehashErr != nil {
		return s.rehashErr
	}
	for i := range s.users {
		if h := s.users[i].facts.PasswordHash; s.users[i].facts.ID == r.User && h != nil && *h == r.Old {
			s.users[i].facts.PasswordHash = &r.New
		}
	}
	return nil
}

func (s *fakeStore) RecordHistory(_ context.Context, h login.History) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, h)
	return nil
}

// fakeFailures counts by the key as the store does, and blocks at the allowed count.
type fakeFailures struct {
	mu     sync.Mutex
	counts map[string]int
	limit  int
	// noRead holds the users whose own block check is refused; ownChecks counts the checks
	// BlockedOwn passed.
	noRead    map[entity.UserID]bool
	ownChecks int
}

func (f *fakeFailures) keyOf(k loginfailure.Key) string {
	if k.Kind == loginfailure.KindSecondFactor {
		return string(k.Kind) + "|" + k.UserID.String() + "|" + k.ClientIP.String()
	}
	k.UserID = entity.UserID{}
	return string(k.Kind) + "|" + k.ProviderSlug + "|" + k.LoginName + "|" + k.ClientIP.String()
}

func (f *fakeFailures) Blocked(_ context.Context, k loginfailure.Key) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[f.keyOf(k)] >= f.limit, nil
}

func (f *fakeFailures) BlockedOwn(ctx context.Context, k loginfailure.Key) (bool, error) {
	if err := ownRead(ctx, k.UserID, f.noRead); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ownChecks++
	return f.counts[f.keyOf(k)] >= f.limit, nil
}

func (f *fakeFailures) Record(_ context.Context, k loginfailure.Key) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts[f.keyOf(k)]++
	return nil
}

func (f *fakeFailures) Clear(_ context.Context, k loginfailure.Key) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.counts, f.keyOf(k))
	return nil
}

// world is a Flow over the fakes with a password instance and users.
type world struct {
	flow       *loginservice.Flow
	store      *fakeStore
	failures   *fakeFailures
	env        authplugintest.Env
	methods    *fakeMethods
	identities *fakeIdentities
}

const failureLimit = 3

func testIP() netip.Addr { return netip.MustParseAddr("192.0.2.10") }

func newWorld(t *testing.T) *world {
	t.Helper()
	env := authplugintest.NewEnv()
	store := newFakeStore(env.Clock.Now)
	failures := &fakeFailures{counts: map[string]int{}, limit: failureLimit}
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	store.instances = []login.Instance{{
		ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: "password", Name: "Password", Kind: "password", Enabled: true, Settings: settings,
	}}
	methods := &fakeMethods{store: store, plugins: map[string]login.Method{}}
	identities := &fakeIdentities{store: store}
	flow, err := loginservice.New(loginservice.Deps{
		Store: store, Failures: failures, Methods: methods, Rand: env.Rand, Now: env.Clock.Now, Hasher: fakeHasher{t}, Identities: identities, Bcrypt: fakeBcrypt{}, Options: login.DefaultOptions(),
		Redirect: login.RedirectOptions{CallbackBase: "https://bai.example/api", ReturnOrigins: []string{"https://webui.example"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &world{flow: flow, store: store, failures: failures, env: env, methods: methods, identities: identities}
}

func (w *world) addUser(t *testing.T, name, password string, mod func(*login.Facts)) entity.UserID {
	t.Helper()
	hash := hashOf(t, password)
	f := login.Facts{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Email: name + "@example.com", DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash, Active: true, Ready: true, EmailVerified: true}
	if mod != nil {
		mod(&f)
	}
	w.store.users = append(w.store.users, user{name: name, facts: f})
	return f.ID
}

func (w *world) ctx() context.Context {
	return requestctx.WithClientIP(context.Background(), testIP())
}

// externalKind is the kind of the fake external credential method.
const externalKind = "external"

// fakeMethods opens the password method for the instances of the kind password, the fake external
// method for the kind external and the plugin configured for the slug for the kind oidc.
type fakeMethods struct {
	store   *fakeStore
	plugins map[string]login.Method
}

func (m *fakeMethods) Enabled(kind string) bool {
	return kind == "password" || kind == externalKind || kind == "oidc"
}

func (m *fakeMethods) Open(inst login.Instance) (login.Method, error) {
	switch inst.Kind {
	case "password":
		return fakePassword{store: m.store}, nil
	case externalKind:
		return fakeExternal{}, nil
	case "oidc":
		return m.plugins[inst.Slug], nil
	}
	return nil, fmt.Errorf("the kind %q is not registered", inst.Kind)
}

type fakePassword struct{ store *fakeStore }

func (fakePassword) Form() login.Form { return login.FormCredential }

func (fakePassword) Continue(context.Context, []byte, map[string]string) (login.Verdict, error) {
	return login.Verdict{Failure: &login.Failure{Class: login.FailureInvalidCredentials}}, nil
}

func (m fakePassword) Authenticate(ctx context.Context, username, password string) (login.Verdict, error) {
	f, found, err := m.store.UserByName(ctx, username)
	if err != nil {
		return login.Verdict{}, err
	}
	if !found || f.PasswordHash == nil || !login.VerifyPassword(*f.PasswordHash, password, fakeBcrypt{}) {
		return login.Verdict{Failure: &login.Failure{Class: login.FailureInvalidCredentials}}, nil
	}
	if !f.Active {
		return login.Verdict{Failure: &login.Failure{Class: login.FailureRejected, Reason: login.ReasonUserInactive}}, nil
	}
	return login.Verdict{Subject: f.ID.String()}, nil
}

// The names of the fake external method: the name decides the answer.
const (
	extOK    = "ext-ok"
	extInput = "ext-input"
	extACR   = "ext-acr"
	extDown  = "ext-down"
	extDeny  = "ext-deny"
	extLoop  = "ext-loop"
	extCode  = "1234"
)

type fakeExternal struct{}

func (fakeExternal) Form() login.Form { return login.FormCredential }

func extIdentity(name string) *login.External {
	ext := &login.External{Issuer: "dir", Subject: "sub-" + name, Profile: login.ExternalProfile{Username: name, Email: name + "@example.org", EmailVerified: true}}
	if name == extACR {
		ext.ACR = "mfa"
	}
	return ext
}

func (fakeExternal) Authenticate(_ context.Context, username, password string) (login.Verdict, error) {
	switch {
	case username == extDown:
		return login.Verdict{Failure: &login.Failure{Class: login.FailureUnavailable, Err: fmt.Errorf("down")}}, nil
	case username == extDeny:
		return login.Verdict{Failure: &login.Failure{Class: login.FailureRejected, Reason: "denied"}}, nil
	case password != "pw":
		return login.Verdict{Failure: &login.Failure{Class: login.FailureInvalidCredentials}}, nil
	case username == extInput || username == extLoop:
		return login.Verdict{Input: &login.InputRequest{Prompt: "enter the code", Fields: []login.InputField{{Name: "otp", Label: "Code"}}, Carry: []byte("kept")}}, nil
	}
	return login.Verdict{External: extIdentity(username)}, nil
}

func (fakeExternal) Continue(_ context.Context, carry []byte, inputs map[string]string) (login.Verdict, error) {
	if string(carry) == "kept" && len(inputs) == 1 && inputs["otp"] == "again" {
		// A method that keeps asking.
		return login.Verdict{Input: &login.InputRequest{Prompt: "again", Fields: []login.InputField{{Name: "otp", Label: "Code"}}, Carry: []byte("kept")}}, nil
	}
	// Only the fields the step asked for reach the method.
	if string(carry) != "kept" || len(inputs) != 1 || inputs["otp"] != extCode {
		return login.Verdict{Failure: &login.Failure{Class: login.FailureInvalidCredentials}}, nil
	}
	return login.Verdict{External: extIdentity(extInput)}, nil
}

// fakeIdentities resolves an identity: an answer set by the test for its subject comes first, then
// the links of the fake store (an unlinked identity is a link to ask under the policy reauth_link),
// and any other identity is denied.
type fakeIdentities struct {
	store   *fakeStore
	mu      sync.Mutex
	answers map[string]login.Resolved
	seen    []login.External
}

func (f *fakeIdentities) set(subject string, r login.Resolved) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answers == nil {
		f.answers = map[string]login.Resolved{}
	}
	f.answers[subject] = r
}

func (f *fakeIdentities) Resolve(_ context.Context, provider entity.AuthProviderID, ext login.External) (login.Resolved, error) {
	r, ok := f.answer(ext)
	if ok {
		return r, nil
	}
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if u, ok := f.store.identities[provider.String()+"|"+ext.Issuer+"|"+ext.Subject]; ok {
		return login.Resolved{Kind: login.ResolvedUser, UserID: u}, nil
	}
	if f.store.reauthLink[provider.String()] {
		return login.Resolved{Kind: login.ResolvedLinkRequired}, nil
	}
	return login.Resolved{Kind: login.ResolvedDenied}, nil
}

// answer records the identity and returns the answer the test set for its subject.
func (f *fakeIdentities) answer(ext login.External) (login.Resolved, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, ext)
	r, ok := f.answers[ext.Subject]
	return r, ok
}

// Link links the identity unless the user is a superadmin or the instance has no policy reauth_link.
func (f *fakeIdentities) Link(_ context.Context, provider entity.AuthProviderID, ext login.External, user entity.UserID) (login.Resolved, error) {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	facts, found, _ := f.store.userFacts(user)
	if !found || facts.IsSuperadmin || !f.store.reauthLink[provider.String()] {
		return login.Resolved{Kind: login.ResolvedDenied}, nil
	}
	f.store.identities[provider.String()+"|"+ext.Issuer+"|"+ext.Subject] = user
	return login.Resolved{Kind: login.ResolvedUser, UserID: user}, nil
}
