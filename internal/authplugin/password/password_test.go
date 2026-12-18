package password_test

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
)

type usersByName map[string]login.Facts

func (u usersByName) UserByName(_ context.Context, name string) (login.Facts, bool, error) {
	f, ok := u[name]
	return f, ok, nil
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
		"alice": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hash, Active: true},
		"off":   {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), PasswordHash: &hashInactive},
	}
	authplugintest.RunCredential(t, authplugintest.CredentialCase{
		Instance: authplugintest.Instance{
			Provider: password.New(users), Settings: []byte(`{"username_label":"Email"}`),
		},
		Valid:    authplugin.Credential{Username: "alice", Password: "pw-alice"},
		Invalid:  authplugin.Credential{Username: "alice", Password: "wrong"},
		Unknown:  authplugin.Credential{Username: "nobody", Password: "pw-alice"},
		Rejected: &authplugin.Credential{Username: "off", Password: "pw-off"},
	})
}

func TestAUserWithNoPasswordIsAnInvalidCredential(t *testing.T) {
	users := usersByName{"sso": {ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Active: true}}
	reg := authplugintest.Register(t, password.New(users))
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
