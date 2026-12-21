package authprovider

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The built-in password instance, inserted by `0069_login_foundation.sql`. Its slug is reserved:
// no other instance has it, it is never purged and its kind never changes. It can be disabled;
// while it is disabled only a superadmin logs in with it.
const (
	BuiltinPasswordSlug = "password"
	BuiltinPasswordKind = "password"
)

// IsBuiltin reports whether the slug is that of the built-in password instance.
func IsBuiltin(slug string) bool { return slug == BuiltinPasswordSlug }

// CheckCreate refuses a create that names the reserved slug or the kind password: the built-in
// instance is the only one of that kind.
func CheckCreate(slug, kind string) error {
	if IsBuiltin(slug) {
		return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).
			WithMsg("the slug " + BuiltinPasswordSlug + " is reserved for the built-in password instance")
	}
	if kind == BuiltinPasswordKind {
		return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).
			WithMsg("the kind " + BuiltinPasswordKind + " has the built-in instance only")
	}
	return nil
}

// CheckPurge refuses the purge of the built-in password instance.
func CheckPurge(slug string) error {
	if IsBuiltin(slug) {
		return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
			WithMsg("the built-in password instance cannot be purged: disable it instead")
	}
	return nil
}

// CheckBuiltinUpdate refuses an update of the built-in password instance that changes more than
// its name, rank and enabled state: the other fields are the template and the settings of an
// external IdP, which the instance has none of.
func CheckBuiltinUpdate(slug string, in UpdateInput) error {
	if !IsBuiltin(slug) {
		return nil
	}
	rest := in
	rest.Name, rest.Rank, rest.Enabled = nil, nil, nil
	if !rest.IsEmpty() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
			WithMsg("the built-in password instance takes only name, rank and enabled")
	}
	return nil
}

// ProvisioningCreate is the provisioning that creates a user from the template.
const ProvisioningCreate = "create"
