package authprovider

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The built-in password instance, inserted by `0066_login_foundation.sql`. Its slug is reserved:
// no other instance has it, it is never purged and its kind never changes. It can be disabled;
// while it is disabled only a superadmin logs in with it.
const (
	BuiltinPasswordSlug = "password"
	BuiltinPasswordKind = "password"
)

// IsBuiltin reports whether the slug is that of the built-in password instance.
func IsBuiltin(slug string) bool { return slug == BuiltinPasswordSlug }

// CheckCreate refuses a create that names the reserved slug, so an instance never takes the
// place of the built-in one.
func CheckCreate(slug string) error {
	if IsBuiltin(slug) {
		return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).
			WithMsg("the slug " + BuiltinPasswordSlug + " is reserved for the built-in password instance")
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

// CheckKindChange refuses a change of the kind of the built-in password instance. The kind of
// every other instance does not change either: the API has no field for it.
func CheckKindChange(slug, kind string) error {
	if IsBuiltin(slug) && kind != BuiltinPasswordKind {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
			WithMsg("the kind of the built-in password instance cannot change")
	}
	return nil
}

// The roles an instance may give, in the order of the cap: a user, then an admin, then a
// monitor. A superadmin is never given by an instance.
const (
	RoleUser    = "user"
	RoleAdmin   = "admin"
	RoleMonitor = "monitor"
)

func roleRank(role string) (int, bool) {
	switch role {
	case RoleUser:
		return 0, true
	case RoleAdmin:
		return 1, true
	case RoleMonitor:
		return 2, true
	}
	return 0, false
}

// CheckTemplate checks that the role a created user gets is a role an instance may give and is
// not above the cap of the instance. The database checks the values of both columns and does not
// check their order.
func CheckTemplate(createRole, roleCap string) error {
	created, ok := roleRank(createRole)
	if !ok {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg("create_role is not user, admin or monitor")
	}
	limit, ok := roleRank(roleCap)
	if !ok {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg("role_cap is not user, admin or monitor")
	}
	if created > limit {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg("create_role is above role_cap")
	}
	return nil
}
