package app

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
)

type usersByName map[string]login.Facts

func (u usersByName) UserByName(_ context.Context, name string) (login.Facts, bool, error) {
	f, ok := u[name]
	return f, ok, nil
}

func TestTheLoginMethodTellsTheFailuresAsValues(t *testing.T) {
	hash := "pbkdf2_sha256$1$73616c74$00"
	users := usersByName{"off": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash}}
	reg := authplugintest.Register(t, &passwordProvider{users: users})
	m, err := (loginMethods{registry: reg, env: authplugintest.NewEnv().Env}).Open(login.Instance{Slug: "password", Kind: "password"})
	if err != nil || m.Form() != login.FormCredential {
		t.Fatalf("method = %v, %v", m, err)
	}
	v, err := m.Authenticate(context.Background(), "nobody", "pw")
	if err != nil || v.Failure == nil || v.Failure.Class != login.FailureInvalidCredentials {
		t.Fatalf("verdict = %+v, %v; want invalid credentials", v, err)
	}
}

type unknownForm struct{}

func (unknownForm) Check(context.Context) error { return nil }

type unknownFormProvider struct{}

func (unknownFormProvider) Descriptor() authplugin.Descriptor {
	settings, _ := entityext.NewShape[struct{}](nil)
	return authplugin.Descriptor{Name: "odd", Settings: settings, Disableable: entityext.CannotDisable}
}

func (unknownFormProvider) Configure(authplugin.Env, authplugin.Config) (authplugin.Method, error) {
	return unknownForm{}, nil
}

func TestAMethodOfNoKnownFormIsNotOpened(t *testing.T) {
	reg := authplugintest.Register(t, unknownFormProvider{})
	if _, err := (loginMethods{registry: reg, env: authplugintest.NewEnv().Env}).Open(login.Instance{Slug: "odd", Kind: "odd"}); err == nil {
		t.Fatal("Open accepted a method with no form")
	}
}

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

func TestThePasswordPluginPassesTheContract(t *testing.T) {
	hash := hashOf(t, "pw-alice")
	hashInactive := hashOf(t, "pw-off")
	users := usersByName{
		"alice": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash, Active: true, Ready: true, EmailVerified: true},
		"off":   {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hashInactive},
	}
	authplugintest.RunCredential(t, authplugintest.CredentialCase{
		Instance: authplugintest.Instance{
			Provider: &passwordProvider{users: users}, Settings: []byte(`{"username_label":"Email"}`),
		},
		Valid:    authplugin.Credential{Username: "alice", Password: "pw-alice"},
		Invalid:  authplugin.Credential{Username: "alice", Password: "wrong"},
		Unknown:  authplugin.Credential{Username: "nobody", Password: "pw-alice"},
		Rejected: &authplugin.Credential{Username: "off", Password: "pw-off"},
	})
}

func TestAUserWithNoPasswordIsAnInvalidCredential(t *testing.T) {
	users := usersByName{"sso": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Active: true}}
	reg := authplugintest.Register(t, &passwordProvider{users: users})
	m, err := (loginMethods{registry: reg, env: authplugintest.NewEnv().Env}).Open(login.Instance{Slug: "password", Kind: "password"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.Authenticate(context.Background(), "sso", "x")
	if err != nil || v.Failure == nil || v.Failure.Class != login.FailureInvalidCredentials {
		t.Fatalf("verdict = %+v, %v; want invalid credentials", v, err)
	}
}

func TestAnInactiveUserIsRejectedWithTheReasonOfTheDomain(t *testing.T) {
	hash := hashOf(t, "pw")
	users := usersByName{"off": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash}}
	reg := authplugintest.Register(t, &passwordProvider{users: users})
	m, err := (loginMethods{registry: reg, env: authplugintest.NewEnv().Env}).Open(login.Instance{Slug: "password", Kind: "password"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.Authenticate(context.Background(), "off", "pw")
	if err != nil || v.Failure == nil || v.Failure.Class != login.FailureRejected || v.Failure.Reason != login.ReasonUserInactive {
		t.Fatalf("verdict = %+v, %v; want a rejection for an inactive user", v, err)
	}
}

// fakeResolver answers every Resolve with one result.
type fakeResolver struct {
	res useridentity.Result
	err error
}

func (f fakeResolver) Resolve(context.Context, useridentity.ResolveInput) (useridentity.Result, error) {
	return f.res, f.err
}

func (f fakeResolver) Link(context.Context, useridentity.LinkInput) (useridentity.Result, error) {
	return f.res, f.err
}

func TestTheIdentityResolverTellsTheRejectionsAsValues(t *testing.T) {
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	tests := map[string]struct {
		res  fakeResolver
		want login.ResolvedKind
	}{
		"a linked user":                 {fakeResolver{res: useridentity.Result{Kind: useridentity.KindExisting, UserID: user}}, login.ResolvedUser},
		"a link to be asked":            {fakeResolver{res: useridentity.Result{Kind: useridentity.KindLinkRequired}}, login.ResolvedLinkRequired},
		"a denied identity":             {fakeResolver{err: useridentity.ErrDenied}, login.ResolvedDenied},
		"a conflict":                    {fakeResolver{err: useridentity.ErrConflict}, login.ResolvedDenied},
		"an unverified email ownership": {fakeResolver{err: &useridentity.UserError{Err: useridentity.ErrOwnershipUnverified, UserID: user}}, login.ResolvedDenied},
		"an invalid identity":           {fakeResolver{err: fmt.Errorf("%w: the issuer is required", useridentity.ErrInvalidIdentity)}, login.ResolvedDenied},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := identityResolver{store: tt.res}.Resolve(t.Context(), entity.AuthProviderID{}, login.External{Issuer: "i", Subject: "s"})
			if err != nil || got.Kind != tt.want {
				t.Fatalf("Resolve = %+v, %v; want %s", got, err, tt.want)
			}
		})
	}
	boom := errors.New("the database is down")
	if _, err := (identityResolver{store: fakeResolver{err: boom}}).Resolve(t.Context(), entity.AuthProviderID{}, login.External{}); !errors.Is(err, boom) {
		t.Errorf("a failure of the server is %v, want it returned", err)
	}
}

func TestOnlyAnIdentityLinkedNowIsMarkedLinked(t *testing.T) {
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	for _, tc := range []struct {
		kind useridentity.Kind
		want bool
	}{{useridentity.KindExisting, false}, {useridentity.KindCreated, false}, {useridentity.KindLinked, true}} {
		kind, want := tc.kind, tc.want
		got, err := identityResolver{store: fakeResolver{res: useridentity.Result{Kind: kind, UserID: user}}}.Resolve(t.Context(), entity.AuthProviderID{}, login.External{Issuer: "i", Subject: "s"})
		if err != nil || got.Kind != login.ResolvedUser || got.Linked != want {
			t.Errorf("%s: %+v, %v; want Linked %v", kind, got, err, want)
		}
	}
}

func TestTheExternalIdentityCarriesTheACROfTheAssertion(t *testing.T) {
	ext := externalOf(authplugin.Assertion{Issuer: "idp", Subject: "s", ACR: "mfa", RefreshToken: "r"})
	if ext.ACR != "mfa" || ext.Issuer != "idp" || ext.Subject != "s" || ext.RefreshToken != "r" {
		t.Errorf("externalOf = %+v, want the ACR and the identity of the assertion", ext)
	}
	if got := externalOf(authplugin.Assertion{}).ACR; got != "" {
		t.Errorf("an assertion with no ACR gives %q", got)
	}
}
