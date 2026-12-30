package loginservice_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/loginmethodtest"
)

// oidcIdP is an OIDC instance of the world with an IdP of its own, and the user alice linked.
type oidcIdP struct {
	idp  *authplugintest.FakeIdP
	inst login.Instance
	user entity.UserID
}

// addOIDC adds an oidc instance with the slug on a new IdP and links the IdP user `sub` to a new user.
func (w *world) addOIDC(t *testing.T, slug, sub string, mod func(*login.Facts)) oidcIdP {
	t.Helper()
	o := w.addOIDCInstance(t, slug)
	user := w.addUser(t, "user-"+sub, "pw", mod)
	w.store.identities[o.inst.ID.String()+"|"+o.idp.Issuer+"|"+sub] = user
	o.user = user
	return o
}

// addOIDCInstance adds an oidc instance with the slug on a new IdP, with no linked user.
func (w *world) addOIDCInstance(t *testing.T, slug string) oidcIdP {
	t.Helper()
	idp := authplugintest.NewFakeIdP(t, w.env.Clock, "bai-"+slug, "secret-"+slug)
	m := authplugintest.NewOIDCMethod(t, w.env.Env, idp)
	w.methods.plugins[slug] = loginmethodtest.Redirect(m)
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	inst := login.Instance{ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: slug, Name: slug, Kind: "oidc", Enabled: true, Settings: settings}
	w.store.instances = append(w.store.instances, inst)
	return oidcIdP{idp: idp, inst: inst}
}

// setIdPRequiresSecondFactor makes the instance ask every user of its logins for the second factor.
func (w *world) setIdPRequiresSecondFactor(o oidcIdP) {
	for i := range w.store.instances {
		if w.store.instances[i].ID == o.inst.ID {
			w.store.instances[i].RequireSecondFactor = true
		}
	}
}

// allowACR puts the ACR in the allow list of the instance.
func (w *world) allowACR(o oidcIdP, acr string) {
	for i := range w.store.instances {
		if w.store.instances[i].ID == o.inst.ID {
			w.store.instances[i].AllowedACRs = append(w.store.instances[i].AllowedACRs, acr)
		}
	}
}

// setTOTPActivated marks the user as one that enrolled a TOTP key.
func (w *world) setTOTPActivated(id entity.UserID) {
	for i := range w.store.users {
		if w.store.users[i].facts.ID == id {
			w.store.users[i].facts.TOTPActivated = true
		}
	}
}
