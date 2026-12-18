package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
)

type usersByName map[string]login.Facts

func (u usersByName) UserByName(_ context.Context, name string) (login.Facts, bool, error) {
	f, ok := u[name]
	return f, ok, nil
}

func TestTheLoginMethodTellsTheFailuresAsValues(t *testing.T) {
	hash := "pbkdf2_sha256$1$73616c74$00"
	users := usersByName{"off": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash}}
	reg := authplugintest.Register(t, password.New(users))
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
