package authplugin

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Kind is the entity kind of the entity extensions of a login method instance (BEP-1096, BEP-1101):
// the kinds password, ldap, webhook, oidc and oauth2. `entity_extensions` stores the enabled
// state with it.
const Kind entityext.Kind = "auth_provider"

// Spec is what the login reads of an entity extension: the Provider.
type Spec struct {
	Provider Provider
}

// Registry is the registry of the kinds of login method.
type Registry = entityext.Registry[Spec]

// NewRegistry returns an empty Registry of Kind. app registers the built-in kinds with Register.
func NewRegistry() *Registry { return entityext.NewRegistry[Spec](Kind) }

// Register puts p in r under the name of its Descriptor.
func Register(r *Registry, p Provider) error {
	if p == nil {
		return errors.New("auth plugin: Provider is nil")
	}
	d := p.Descriptor()
	return r.Register(entityext.Extension[Spec]{
		Name: d.Name, Settings: d.Settings, Secret: d.Secret, Spec: Spec{Provider: p}, Disableable: d.Disableable,
	})
}
