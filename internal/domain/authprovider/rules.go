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

// The roles an instance may give: a user or an admin. A login never gives a monitor or a
// superadmin.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// ProvisioningCreate is the provisioning that creates a user from the template.
const ProvisioningCreate = "create"

// CheckTemplate checks the creation template of an instance for the operation op (create or
// update): the role a created user gets and the cap of the instance are a user or an admin, and
// the cap `user` gives only a user. createRole is empty when the template has no role, which is
// invalid input when provisioning is create. The database checks the same rule
// (`ck_auth_providers_create_role_cap`, `ck_auth_providers_create_template`).
//
// The cap limits the role the instance gives: to a user it creates, to an account it links and
// in the sync. It does not change the role of an existing user and does not stop a login.
func CheckTemplate(op errcode.Operation, provisioning, createRole, roleCap string) error {
	invalid := func(msg string) error { return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg) }
	if createRole == "" && provisioning == ProvisioningCreate {
		return invalid("create_role is required when provisioning is create")
	}
	if createRole != "" && createRole != RoleUser && createRole != RoleAdmin {
		return invalid("create_role is not user or admin")
	}
	if roleCap != RoleUser && roleCap != RoleAdmin {
		return invalid("role_cap is not user or admin")
	}
	if roleCap == RoleUser && createRole == RoleAdmin {
		return invalid("create_role is above role_cap")
	}
	return nil
}
