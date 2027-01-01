package project

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The limits of the text columns of `projects`, in characters.
const (
	MaxNameLength        = 64
	MaxDescriptionLength = 512
	MaxIntegrationLength = 512
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create. A Type left nil takes the default of WithDefaults, and a
// personal project is not created here. A policy or profile id left out takes the default policy
// of the kind, or none.
type CreateInput struct {
	DomainID         entity.DomainID
	Name             string
	Type             *Kind
	Description      *string
	IntegrationName  *string
	ResourcePolicyID *entity.ResourcePolicyID
	StoragePolicyID  *entity.StoragePolicyID
	StorageProfileID *entity.StorageProfileID
	SessionProfileID *entity.SessionProfileID
}

// SetsPolicy reports whether the input sets a value only a superadmin may set.
func (in CreateInput) SetsPolicy() bool {
	return in.ResourcePolicyID != nil || in.StoragePolicyID != nil || in.StorageProfileID != nil || in.SessionProfileID != nil
}

// DefaultKind is the type of a create that names none.
const DefaultKind = KindGeneral

// WithDefaults returns the input with the defaults in the values left nil. Every create path
// takes its defaults here.
func (in CreateInput) WithDefaults() CreateInput {
	if in.Type == nil {
		k := DefaultKind
		in.Type = &k
	}
	return in
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if k := *in.WithDefaults().Type; k != KindGeneral && k != KindModelStore {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg("type is general or model-store")
	}
	if err := checkText(errcode.Create, textField{"name", MaxNameLength, true}, &in.Name); err != nil {
		return err
	}
	if err := checkText(errcode.Create, textField{"description", MaxDescriptionLength, false}, in.Description); err != nil {
		return err
	}
	return checkText(errcode.Create, textField{"integrationName", MaxIntegrationLength, false}, in.IntegrationName)
}

// UpdateInput is the input of an update. A field left out stays, and a field set to null is
// cleared where the field allows it: the name does not.
type UpdateInput struct {
	Name             patch.Value[string]
	Description      patch.Value[string]
	IntegrationName  patch.Value[string]
	ResourcePolicyID patch.Value[entity.ResourcePolicyID]
	StoragePolicyID  patch.Value[entity.StoragePolicyID]
	StorageProfileID patch.Value[entity.StorageProfileID]
	SessionProfileID patch.Value[entity.SessionProfileID]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Description.IsOmitted() && in.IntegrationName.IsOmitted() &&
		in.ResourcePolicyID.IsOmitted() && in.StoragePolicyID.IsOmitted() &&
		in.StorageProfileID.IsOmitted() && in.SessionProfileID.IsOmitted()
}

// SetsPolicy reports whether the input changes a value only a superadmin may change.
func (in UpdateInput) SetsPolicy() bool {
	return !in.ResourcePolicyID.IsOmitted() || !in.StoragePolicyID.IsOmitted() ||
		!in.StorageProfileID.IsOmitted() || !in.SessionProfileID.IsOmitted()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg("name cannot be null")
	}
	for _, f := range []struct {
		name string
		v    patch.Value[string]
		max  int
		req  bool
	}{
		{"name", in.Name, MaxNameLength, true},
		{"description", in.Description, MaxDescriptionLength, false},
		{"integrationName", in.IntegrationName, MaxIntegrationLength, false},
	} {
		if s, ok := f.v.Get(); ok {
			if err := checkText(errcode.Update, textField{f.name, f.max, f.req}, &s); err != nil {
				return err
			}
		}
	}
	return nil
}

// UpdateItem is one project of a partial bulk update.
type UpdateItem struct {
	ID    entity.ProjectID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ProjectID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Conflicts are the conflicts a request on a purged project answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(Type()) }

// CheckUpdatable returns a conflict for a project whose purge is requested or under way,
// which no update changes.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return Conflicts().Update()
	}
	return nil
}

// CheckSoftDelete rejects the soft delete of a personal project, which the purge of its
// owner removes.
func CheckSoftDelete(kind Kind) error {
	if kind == KindPersonal {
		return errcode.NewEntity(Type(), errcode.SoftDelete, errcode.Conflict).WithMsg("a personal project is deleted with its owner")
	}
	return nil
}

// CheckPurgeRequest rejects the purge request of a personal project that has an owner.
func CheckPurgeRequest(kind Kind, hasOwner bool) error {
	if kind == KindPersonal && hasOwner {
		return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("a personal project is purged with its owner")
	}
	return nil
}

// CheckJoin rejects a join to a project that is not ready or is personal. op is the operation
// that joins: Update for a membership change and Create for the create of a user.
func CheckJoin(op errcode.Operation, kind Kind, state lifecycle.State) error {
	switch {
	case state != lifecycle.StateReady:
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("users join a ready project only")
	case kind == KindPersonal:
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("users do not join a personal project")
	}
	return nil
}

// CheckLeave rejects a leave from a model-store project.
func CheckLeave(kind Kind) error {
	if kind == KindModelStore {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("users do not leave a model-store project")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each project once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ProjectID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(ids) == 0:
		return invalid("no project is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d projects are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ProjectID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("project %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// MaxPersonalNameBase is the length the username is cut to in the name of a personal project.
const MaxPersonalNameBase = 60

// MaxPersonalNameAttempt is the last suffix `-n` tried before the id of the user is the name.
const MaxPersonalNameAttempt = 999

// PersonalName returns the name of the personal project of a user: the username with each
// character the project name does not allow changed to `-`, cut to MaxPersonalNameBase. attempt
// is 0 for the first try and n, 2 to MaxPersonalNameAttempt, for the suffix `-n`.
func PersonalName(username string, attempt int) string {
	var b strings.Builder
	for _, r := range username {
		if r == '.' || r == '-' || r == '_' || isLetterOrDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	runes := []rune(b.String())
	if len(runes) > MaxPersonalNameBase {
		runes = runes[:MaxPersonalNameBase]
	}
	if attempt == 0 {
		return string(runes)
	}
	return string(runes) + "-" + strconv.Itoa(attempt)
}

func isLetterOrDigit(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127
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
