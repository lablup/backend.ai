package authprovider

import (
	"encoding/json"
	"net/url"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Kinds is what the store reads of the registry of the kinds of login method, whatever the
// spec type of the registry is: `*entityext.Registry[authplugin.Spec]` implements it.
type Kinds interface {
	// CheckChange checks that the kind of a new instance is registered and enabled.
	CheckChange(from *entityext.Name, to entityext.Name, secretGiven bool) error
	// Validate checks the settings and the secret against the shapes of the kind and returns
	// the settings.
	Validate(op errcode.Operation, name entityext.Name, settings, secret json.RawMessage) (entityext.Settings, error)
	// List describes the kinds; all false leaves out the disabled ones.
	List(all bool) []entityext.Description
}

// Addresser gives the addresses an instance registers at the IdP: the callback of a redirect
// method and the back-channel logout of a kind that has one. The app implements it with the
// plugin of the kind and the public address of the server.
type Addresser interface {
	Addresses(kind, slug string, settings entityext.Settings, secret json.RawMessage) Addresses
}

// NoAddresses is the Addresser that gives none.
type NoAddresses struct{}

// Addresses returns no address.
func (NoAddresses) Addresses(string, string, entityext.Settings, json.RawMessage) Addresses {
	return Addresses{}
}

// TestTarget is what the connection test of an instance needs: the kind, the slug and the
// settings and the decrypted secret to configure the plugin with.
type TestTarget struct {
	Kind     string
	Slug     string
	Settings entityext.Settings
	// Secret is the decrypted secret JSON object, nil for none. Do not log it.
	Secret json.RawMessage
}

// MergeSecret applies an update of the secret to the stored one: a key of patch that is not
// null replaces the key, one that is null removes it, and a key that patch leaves out stays.
// current is the stored JSON object, nil for none. The result is nil when no key is left.
func MergeSecret(op errcode.Operation, current, patch json.RawMessage) (json.RawMessage, error) {
	merged := map[string]json.RawMessage{}
	if current != nil {
		if err := json.Unmarshal(current, &merged); err != nil {
			return nil, errcode.NewEntity(Type(), op, errcode.Internal).Wrap(err)
		}
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &changes); err != nil || changes == nil {
		return nil, Invalid(op, "secret must be an object")
	}
	for k, v := range changes {
		if string(v) == "null" {
			delete(merged, k)
			continue
		}
		merged[k] = v
	}
	if len(merged) == 0 {
		return nil, nil
	}
	return json.Marshal(merged)
}

// SecretFields returns the names of the keys of a stored secret that have a value, in name
// order. A nil secret has none.
func SecretFields(secret json.RawMessage) ([]string, error) {
	out := []string{}
	if secret == nil {
		return out, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(secret, &m); err != nil {
		return nil, errcode.NewEntity(Type(), errcode.Read, errcode.Internal).Wrap(err)
	}
	for k, v := range m {
		if string(v) != "null" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}

// AddressesOf makes the addresses of an instance from base, the public address of the API
// server with the path prefix of the API (https://api.example.com/api). A method that is not a
// redirect has none, and the back-channel logout is given only to a method that receives it.
// An empty base gives none.
func AddressesOf(base, slug string, redirect, backchannel bool) Addresses {
	if base == "" || !redirect {
		return Addresses{}
	}
	prefix := base + "/v2/auth/redirect/" + url.PathEscape(slug)
	out := Addresses{Callback: prefix + "/callback"}
	if backchannel {
		out.BackchannelLogout = prefix + "/backchannel-logout"
	}
	return out
}

// CheckPair returns invalid input when the settings and the secret of an instance of the kind do
// not fit together: an ldap instance with a bind_dn needs the secret bind_password and the secret
// needs the bind_dn, since a bind with an empty password is an unauthenticated bind. The settings
// and the secret have passed the shapes of the kind. A nil secret is no secret.
func CheckPair(op errcode.Operation, kind entityext.Name, settings entityext.Settings, secret json.RawMessage) error {
	if kind != "ldap" {
		return nil
	}
	var s struct {
		BindDN string `json:"bind_dn"`
	}
	if err := json.Unmarshal(settings.JSON(), &s); err != nil {
		return Invalid(op, "the ldap settings do not decode")
	}
	var sec struct {
		BindPassword string `json:"bind_password"`
	}
	if secret != nil {
		if err := json.Unmarshal(secret, &sec); err != nil {
			return Invalid(op, "the ldap secret does not decode")
		}
	}
	switch {
	case s.BindDN != "" && sec.BindPassword == "":
		return Invalid(op, "settings.bind_dn needs secret.bind_password")
	case s.BindDN == "" && sec.BindPassword != "":
		return Invalid(op, "secret.bind_password needs settings.bind_dn")
	}
	return nil
}
