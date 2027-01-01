package user

import (
	"fmt"
	"math"
	"net/netip"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The limits of the text columns of `users`, in characters.
const (
	MaxUsernameLength    = 64
	MaxEmailLength       = 64
	MaxFullNameLength    = 64
	MaxDescriptionLength = 500
	MaxIntegrationLength = 512
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create. The zero value of a policy id is no value: the
// default policy of its kind applies.
type CreateInput struct {
	DomainID entity.DomainID
	Email    string
	Username string
	Password *string
	// Role, IsActive, EmailVerified and NeedPasswordChg are nil for the defaults of
	// WithDefaults.
	Role          *Role
	IsActive      *bool
	EmailVerified *bool
	// EmailOwnershipVerified is nil for the default of the creator: true for a superadmin, false
	// for any other administrator (Create decides before WithDefaults). Only a superadmin sets
	// it. A first external login sets what the IdP said.
	EmailOwnershipVerified *bool
	NeedPasswordChg        *bool
	FullName               *string
	Description            *string
	IntegrationName        *string
	AllowedClientIPs       []netip.Prefix
	ResourcePolicyID       *entity.ResourcePolicyID
	StoragePolicyID        *entity.StoragePolicyID
	StorageProfileID       *entity.StorageProfileID
	SessionProfileID       *entity.SessionProfileID
	ContainerUID           *int32
	ContainerMainGID       *int32
	ProjectIDs             []entity.ProjectID
}

// The defaults of a create input left without the value.
const (
	DefaultRole               = RoleUser
	DefaultIsActive           = true
	DefaultEmailVerified      = true
	DefaultEmailOwnership     = false
	DefaultNeedPasswordChange = false
)

// WithDefaults returns the input with the defaults in the values left nil. Every create path
// takes its defaults here.
func (in CreateInput) WithDefaults() CreateInput {
	if in.Role == nil {
		r := DefaultRole
		in.Role = &r
	}
	if in.IsActive == nil {
		v := DefaultIsActive
		in.IsActive = &v
	}
	if in.EmailVerified == nil {
		v := DefaultEmailVerified
		in.EmailVerified = &v
	}
	if in.EmailOwnershipVerified == nil {
		v := DefaultEmailOwnership
		in.EmailOwnershipVerified = &v
	}
	if in.NeedPasswordChg == nil {
		v := DefaultNeedPasswordChange
		in.NeedPasswordChg = &v
	}
	return in
}

// SetsPolicy reports whether the input sets a value only a superadmin may set.
func (in CreateInput) SetsPolicy() bool {
	return in.ResourcePolicyID != nil || in.StoragePolicyID != nil || in.StorageProfileID != nil ||
		in.SessionProfileID != nil || in.ContainerUID != nil || in.ContainerMainGID != nil
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	in = in.WithDefaults()
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
	}
	if !in.Role.Valid() {
		return invalid("role is not one of superadmin, user and monitor")
	}
	if in.Password == nil && *in.NeedPasswordChg {
		return invalid("needPasswordChange needs a password")
	}
	if len(in.ProjectIDs) > MaxBulkItems {
		return invalid(fmt.Sprintf("%d projectIds are named, over the limit %d", len(in.ProjectIDs), MaxBulkItems))
	}
	if err := checkText(errcode.Create, textField{"username", MaxUsernameLength, true}, &in.Username); err != nil {
		return err
	}
	if err := checkText(errcode.Create, textField{"email", MaxEmailLength, true}, &in.Email); err != nil {
		return err
	}
	return checkOptional(errcode.Create, in.FullName, in.Description, in.IntegrationName)
}

// UpdateInput is the input of an update. A field left out stays; a field set to null is
// cleared where the field allows it.
type UpdateInput struct {
	Email         patch.Value[string]
	Username      patch.Value[string]
	Password      patch.Value[string]
	Role          patch.Value[Role]
	IsActive      patch.Value[bool]
	EmailVerified patch.Value[bool]
	// EmailOwnershipVerified is set by a superadmin only. Left out, a change of the address,
	// the letter case aside, sets it to true for a superadmin and to false for any other
	// administrator (EmailOwnershipAfter).
	EmailOwnershipVerified patch.Value[bool]
	NeedPasswordChg        patch.Value[bool]
	FullName               patch.Value[string]
	Description            patch.Value[string]
	IntegrationName        patch.Value[string]
	AllowedClientIPs       patch.Value[[]netip.Prefix]
	DomainID               patch.Value[entity.DomainID]
	ResourcePolicyID       patch.Value[entity.ResourcePolicyID]
	StoragePolicyID        patch.Value[entity.StoragePolicyID]
	StorageProfileID       patch.Value[entity.StorageProfileID]
	SessionProfileID       patch.Value[entity.SessionProfileID]
	ContainerUID           patch.Value[int32]
	ContainerMainGID       patch.Value[int32]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Email.IsOmitted() && in.Username.IsOmitted() && in.Password.IsOmitted() && in.Role.IsOmitted() &&
		in.IsActive.IsOmitted() && in.EmailVerified.IsOmitted() && in.EmailOwnershipVerified.IsOmitted() && in.NeedPasswordChg.IsOmitted() &&
		in.FullName.IsOmitted() && in.Description.IsOmitted() && in.IntegrationName.IsOmitted() &&
		in.AllowedClientIPs.IsOmitted() && in.DomainID.IsOmitted() && in.ResourcePolicyID.IsOmitted() &&
		in.StoragePolicyID.IsOmitted() && in.StorageProfileID.IsOmitted() && in.SessionProfileID.IsOmitted() &&
		in.ContainerUID.IsOmitted() && in.ContainerMainGID.IsOmitted()
}

// SetsPolicy reports whether the input changes a value only a superadmin may change.
func (in UpdateInput) SetsPolicy() bool {
	return !in.ResourcePolicyID.IsOmitted() || !in.StoragePolicyID.IsOmitted() || !in.StorageProfileID.IsOmitted() ||
		!in.SessionProfileID.IsOmitted() || !in.ContainerUID.IsOmitted() || !in.ContainerMainGID.IsOmitted()
}

// Validate checks the input. The fields that cannot be null are checked here.
func (in UpdateInput) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	for name, null := range map[string]bool{
		"email": in.Email.IsNull(), "username": in.Username.IsNull(), "password": in.Password.IsNull(), "role": in.Role.IsNull(),
		"isActive": in.IsActive.IsNull(), "emailVerified": in.EmailVerified.IsNull(), "emailOwnershipVerified": in.EmailOwnershipVerified.IsNull(),
		"needPasswordChange": in.NeedPasswordChg.IsNull(), "domainId": in.DomainID.IsNull(),
		"resourcePolicyId": in.ResourcePolicyID.IsNull(), "storagePolicyId": in.StoragePolicyID.IsNull(),
	} {
		if null {
			return invalid(name + " cannot be null")
		}
	}
	if r, ok := in.Role.Get(); ok && !r.Valid() {
		return invalid("role is not one of superadmin, user and monitor")
	}
	for _, f := range []struct {
		name string
		v    patch.Value[string]
		max  int
	}{
		{"username", in.Username, MaxUsernameLength}, {"email", in.Email, MaxEmailLength},
	} {
		if s, ok := f.v.Get(); ok {
			if err := checkText(errcode.Update, textField{f.name, f.max, true}, &s); err != nil {
				return err
			}
		}
	}
	for _, f := range []struct {
		name string
		v    patch.Value[string]
		max  int
	}{
		{"fullName", in.FullName, MaxFullNameLength}, {"description", in.Description, MaxDescriptionLength},
		{"integrationName", in.IntegrationName, MaxIntegrationLength},
	} {
		if s, ok := f.v.Get(); ok {
			if err := checkText(errcode.Update, textField{f.name, f.max, false}, &s); err != nil {
				return err
			}
		}
	}
	return nil
}

// UpdateItem is one user of a partial bulk update.
type UpdateItem struct {
	ID    entity.UserID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.UserID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// MyUpdateInput is the input of the update of the acting user: the two fields the user
// edits. Force lets the list leave out the address of the request.
type MyUpdateInput struct {
	FullName         patch.Value[string]
	AllowedClientIPs patch.Value[[]netip.Prefix]
	Force            bool
}

// CheckClientIP rejects a list of allowed addresses that leaves out the address of the
// request, unless Force is set.
func (in MyUpdateInput) CheckClientIP(client netip.Addr) error {
	list, ok := in.AllowedClientIPs.Get()
	if !ok || in.Force || len(list) == 0 {
		return nil
	}
	for _, p := range list {
		if p.Contains(client) {
			return nil
		}
	}
	return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).
		WithMsg("allowedClientIps does not hold the address of this request; set force to apply it")
}

// Conflicts are the conflicts a request on a purged user answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(Type()) }

// CheckUpdatable returns a conflict for a user whose purge is requested or under way, which
// no update changes.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if state != lifecycle.StateReady || desired == lifecycle.DesiredPurged {
		return Conflicts().Update()
	}
	return nil
}

// CheckRoleChange rejects a change a user who is not a superadmin may not make: giving the
// role superadmin or monitor, or changing a user who holds one.
func CheckRoleChange(actorIsSuperadmin bool, current Role, in UpdateInput) error {
	if actorIsSuperadmin {
		return nil
	}
	if current.Privileged() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Forbidden).WithMsg("only a superadmin changes a superadmin or a monitor")
	}
	if r, ok := in.Role.Get(); ok && r.Privileged() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Forbidden).WithMsg("only a superadmin gives the role superadmin or monitor")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each user once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.UserID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(ids) == 0:
		return invalid("no user is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d users are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.UserID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("user %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func checkOptional(op errcode.Operation, fullName, description, integration *string) error {
	if err := checkText(op, textField{"fullName", MaxFullNameLength, false}, fullName); err != nil {
		return err
	}
	if err := checkText(op, textField{"description", MaxDescriptionLength, false}, description); err != nil {
		return err
	}
	return checkText(op, textField{"integrationName", MaxIntegrationLength, false}, integration)
}

// textField is the name, the character limit and the emptiness rule of a text field.
type textField struct {
	name     string
	limit    int
	required bool
}

func checkText(op errcode.Operation, f textField, s *string) error {
	name, limit, required := f.name, f.limit, f.required
	if s == nil {
		return nil
	}
	n := utf8.RuneCountInString(*s)
	switch {
	case required && n == 0:
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(name + " is empty")
	case n > limit:
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("%s has %d characters, over the limit %d", name, n, limit))
	}
	return nil
}

// CheckPolicyAccess rejects the change of a policy, a profile or a container account by a
// user who is not a superadmin. sets is SetsPolicy of the input.
func CheckPolicyAccess(op errcode.Operation, role rbac.SystemRole, sets bool) error {
	if sets && role != rbac.Superadmin {
		return errcode.NewEntity(Type(), op, errcode.Forbidden).
			WithMsg("only a superadmin sets the policies, the profiles and the container account")
	}
	return nil
}

// CheckOwnershipAccess rejects the input that sets emailOwnershipVerified by a user who is not a
// superadmin. sets is true when the input sets it.
func CheckOwnershipAccess(op errcode.Operation, role rbac.SystemRole, sets bool) error {
	if sets && role != rbac.Superadmin {
		return errcode.NewEntity(Type(), op, errcode.Forbidden).
			WithMsg("only a superadmin sets emailOwnershipVerified")
	}
	return nil
}

// EmailOwnershipOnCreate returns the value of a create whose input leaves it out: the address
// is verified when a superadmin states it.
func EmailOwnershipOnCreate(role rbac.SystemRole) bool { return role == rbac.Superadmin }

// EmailOwnershipAfter returns the value an update stores, or nil to keep it. A value the input
// sets wins. Else a change of the address, the letter case aside, is stated by the acting
// user: verified for a superadmin, not verified for any other administrator. A change of the
// letter case only keeps the value.
func EmailOwnershipAfter(role rbac.SystemRole, cur User, in UpdateInput) *bool {
	if v, ok := in.EmailOwnershipVerified.Get(); ok {
		return &v
	}
	email, ok := in.Email.Get()
	if !ok || strings.EqualFold(email, cur.Email) {
		return nil
	}
	v := role == rbac.Superadmin
	return &v
}

// CheckNotSelf rejects the update of the acting user by itself unless it is a superadmin.
func CheckNotSelf(actorIsSuperadmin, self bool) error {
	if self && !actorIsSuperadmin {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Forbidden).WithMsg("a user changes itself with updateMyUser")
	}
	return nil
}

// Int32 converts the value of the field name, containerUid or containerMainGid, to int32. A
// value out of the range of int32 is InvalidInput of op.
func Int32(op errcode.Operation, name string, v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(name + " is out of the range of int32")
	}
	return int32(v), nil
}

// EmailLockKey is the key of the advisory lock of an email address. Addresses that differ only
// in case have one key. The writes that decide by the accounts of an address take it: the
// linking and the creation of an external login, and the offer and the answer of an entity
// share to the address.
func EmailLockKey(email string) string {
	lower := strings.ToLower(email)
	return fmt.Sprintf("email/%d:%s", len(lower), lower)
}
