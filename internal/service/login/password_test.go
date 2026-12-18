package loginservice_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	loginservice "github.com/lablup/backend.ai/internal/service/login"
)

type usersByName map[string]login.Facts

func (u usersByName) UserByName(_ context.Context, name string) (login.Facts, bool, error) {
	f, ok := u[name]
	return f, ok, nil
}

func TestThePasswordPluginPassesTheContract(t *testing.T) {
	hash := hashOf(t, "pw-alice")
	hashInactive := hashOf(t, "pw-off")
	users := usersByName{
		"alice": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash, Active: true},
		"off":   {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hashInactive},
	}
	authplugintest.RunCredential(t, authplugintest.CredentialCase{
		Instance: authplugintest.Instance{
			Provider: loginservice.NewPasswordProvider(users), Settings: []byte(`{"username_label":"Email"}`),
		},
		Valid:    authplugin.Credential{Username: "alice", Password: "pw-alice"},
		Invalid:  authplugin.Credential{Username: "alice", Password: "wrong"},
		Unknown:  authplugin.Credential{Username: "nobody", Password: "pw-alice"},
		Rejected: &authplugin.Credential{Username: "off", Password: "pw-off"},
	})
}

func TestAUserWithNoPasswordIsAnInvalidCredential(t *testing.T) {
	users := usersByName{"sso": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Active: true}}
	reg := authplugintest.Register(t, loginservice.NewPasswordProvider(users))
	ext, _ := reg.Get("password")
	m, err := ext.Spec.Provider.Configure(authplugintest.NewEnv().Env, authplugin.Config{Slug: "password"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.(authplugin.CredentialMethod).Authenticate(context.Background(), authplugin.Credential{Username: "sso", Password: "x"})
	if err != authplugin.ErrInvalidCredentials {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}
