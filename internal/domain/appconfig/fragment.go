package appconfig

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Fragment is an app config fragment as the layers exchange it. Settings is a JSON object.
type Fragment struct {
	ID           entity.AppConfigFragmentID
	DefinitionID entity.AppConfigDefinitionID
	// Name is the name of the definition.
	Name      string
	ScopeType ScopeType
	// ScopeID is nil for a public fragment.
	ScopeID   *uuid.UUID
	Settings  []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FragmentType is the entity type of a fragment.
func FragmentType() entity.Type { return entity.AppConfigFragmentKind{}.Type() }

// FragmentScope is the domain or the user a fragment is set in. A nil scope is the public one.
type FragmentScope struct {
	Type ScopeType
	ID   uuid.UUID
}

// Runtime returns the permission graph key of the scope.
func (s FragmentScope) Runtime() entity.RuntimeID {
	if s.Type == ScopeDomain {
		return entity.NewID[entity.DomainKind](s.ID).Runtime()
	}
	return entity.NewID[entity.UserKind](s.ID).Runtime()
}

// FragmentCreateInput is the input of a fragment create. Exactly one of DefinitionID and Name
// names the definition. A nil Scope is the public scope.
type FragmentCreateInput struct {
	DefinitionID *entity.AppConfigDefinitionID
	Name         *string
	Scope        *FragmentScope
	Settings     []byte
}

// ScopeType is the scope type of the fragment the input makes.
func (in FragmentCreateInput) ScopeType() ScopeType {
	if in.Scope == nil {
		return ScopePublic
	}
	return in.Scope.Type
}

// Validate checks the input: one way to name the definition, a name of at most
// MaxNameLength characters, a domain or user scope and a settings object.
func (in FragmentCreateInput) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(FragmentType(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
	}
	if (in.DefinitionID == nil) == (in.Name == nil) {
		return invalid("name the definition by definition id or by name, not both and not neither")
	}
	if in.Name != nil {
		if n := utf8.RuneCountInString(*in.Name); n < 1 || n > MaxNameLength {
			return invalid(fmt.Sprintf("name has %d characters, the allowed range is 1 to %d", n, MaxNameLength))
		}
	}
	if in.Scope != nil && in.Scope.Type != ScopeDomain && in.Scope.Type != ScopeUser {
		return invalid("scope is a domain or a user")
	}
	if _, err := parseObject(in.Settings); err != nil {
		return invalid("settings must be a JSON object")
	}
	return nil
}

// FragmentUpdateInput is the input of a fragment update: Settings replaces all, or Set and
// Unset change top-level keys. A nil slice is left out.
type FragmentUpdateInput struct {
	Settings []byte
	Set      []byte
	Unset    []string
}

// IsEmpty reports whether the input changes nothing.
func (in FragmentUpdateInput) IsEmpty() bool {
	return in.Settings == nil && in.Set == nil && len(in.Unset) == 0
}

// Replaces reports whether the input replaces all the settings.
func (in FragmentUpdateInput) Replaces() bool { return in.Settings != nil }

// Validate checks the input: Settings alone, or Set and Unset; a Settings or Set that is an
// object; no null in Set; no key in both Set and Unset.
func (in FragmentUpdateInput) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(FragmentType(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	if in.IsEmpty() {
		return invalid("give settings, or set and unset")
	}
	if in.Settings != nil {
		if in.Set != nil || len(in.Unset) > 0 {
			return invalid("settings cannot be given with set or unset")
		}
		if _, err := parseObject(in.Settings); err != nil {
			return invalid("settings must be a JSON object")
		}
		return nil
	}
	set := map[string]json.RawMessage{}
	if in.Set != nil {
		var err error
		if set, err = parseObject(in.Set); err != nil {
			return invalid("set must be a JSON object")
		}
	}
	for k, v := range set {
		if string(v) == "null" {
			return invalid(fmt.Sprintf("set holds a null for key %q; use unset to remove a key", k))
		}
		if slices.Contains(in.Unset, k) {
			return invalid(fmt.Sprintf("key %q is in both set and unset", k))
		}
	}
	return nil
}

// UpdateSet is Set as the object the statement merges: `{}` when left out.
func (in FragmentUpdateInput) UpdateSet() []byte {
	if in.Set == nil {
		return []byte("{}")
	}
	return in.Set
}

// FragmentUpdateItem is one item of a partial bulk update.
type FragmentUpdateItem struct {
	ID    entity.AppConfigFragmentID
	Input FragmentUpdateInput
}

// ItemID returns ID.
func (it FragmentUpdateItem) ItemID() entity.AppConfigFragmentID { return it.ID }

// ItemInput returns Input.
func (it FragmentUpdateItem) ItemInput() FragmentUpdateInput { return it.Input }

func parseObject(b []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, fmt.Errorf("not a JSON object")
	}
	return m, nil
}

// FragmentFilter is the filter of the fragment search.
type FragmentFilter struct {
	EntityID     *query.UUIDFilter
	DefinitionID *query.UUIDFilter
	ScopeType    *query.EnumFilter[ScopeType]
	ScopeID      *query.UUIDFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
	Labels       *query.EntityLabelRelationFilter
	Definition   *query.Relation[DefinitionFilter]

	And []FragmentFilter
	Or  []FragmentFilter
	Not []FragmentFilter
}

// FragmentOrderField is a field the fragment search sorts by.
type FragmentOrderField int

// The order fields of the fragment search.
const (
	FragmentOrderCreatedAt FragmentOrderField = iota
)

// FragmentSearchInput is the input of the global search of fragments.
type FragmentSearchInput struct {
	Filter FragmentFilter
	Order  []query.Order[FragmentOrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in FragmentSearchInput) OffsetPage() query.Page { return in.Page }

// FragmentScopedSearchInput is the input of the search of the fragments of one scope.
type FragmentScopedSearchInput struct {
	Scope FragmentScope
	FragmentSearchInput
}

// Merged is the merged settings of one config name.
type Merged struct {
	Name     string
	Settings []byte
}

// MaxMergedNames is the number of names a merged read takes at most.
const MaxMergedNames = 100

// ValidateMergedNames checks the names of a merged read: at least one, at most
// MaxMergedNames, each once.
func ValidateMergedNames(names []string) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(FragmentType(), errcode.Read, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(names) == 0:
		return invalid("no name is given")
	case len(names) > MaxMergedNames:
		return invalid(fmt.Sprintf("%d names are given, over the limit %d", len(names), MaxMergedNames))
	}
	seen := map[string]struct{}{}
	for _, n := range names {
		if _, ok := seen[n]; ok {
			return invalid(fmt.Sprintf("name %q is given twice", n))
		}
		seen[n] = struct{}{}
	}
	return nil
}

// MergeSettings merges JSON objects in order, the later one over the earlier one: objects
// merge key by key and recursively, and an array, a single value and a null replace the
// earlier value.
func MergeSettings(layers [][]byte) ([]byte, error) {
	out := map[string]json.RawMessage{}
	for _, l := range layers {
		m, err := parseObject(l)
		if err != nil {
			return nil, err
		}
		if out, err = mergeObjects(out, m); err != nil {
			return nil, err
		}
	}
	return json.Marshal(out)
}

func mergeObjects(base, over map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		prev, ok := out[k]
		if !ok {
			out[k] = v
			continue
		}
		a, errA := parseObject(prev)
		b, errB := parseObject(v)
		if errA != nil || errB != nil {
			out[k] = v
			continue
		}
		m, err := mergeObjects(a, b)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		out[k] = raw
	}
	return out, nil
}

// The operations of a fragment.

func fragmentOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: FragmentType(), Permission: p, ActionName: action, CodeOperation: code}
}

// FragmentCreateOperation is the create of a public fragment, a global operation.
func FragmentCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: fragmentOperation(rbac.PermissionCreate, "create_app_config_fragment", errcode.Create)}
}

// FragmentScopedCreateOperation is the create of a fragment in a domain or a user.
func FragmentScopedCreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: fragmentOperation(rbac.PermissionCreate, "create_app_config_fragment", errcode.Create)}
}

// FragmentGetOperation is the get of one fragment.
func FragmentGetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: fragmentOperation(rbac.PermissionRead, "get_app_config_fragment", errcode.Read)}
}

// FragmentBulkGetOperation is the partial bulk get.
func FragmentBulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: fragmentOperation(rbac.PermissionRead, "bulk_get_app_config_fragments", errcode.Read)}
}

// FragmentSearchOperation is the global search.
func FragmentSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: fragmentOperation(rbac.PermissionRead, "search_app_config_fragments", errcode.Search)}
}

// FragmentScopedSearchOperation is the search within a scope.
func FragmentScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: fragmentOperation(rbac.PermissionRead, "search_app_config_fragments", errcode.Search)}
}

// FragmentMergedReadOperation is the merged read of the settings of the acting user, decided
// in the user scope of the acting user.
func FragmentMergedReadOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: fragmentOperation(rbac.PermissionRead, "read_my_app_configs", errcode.Read)}
}

// FragmentPublicReadOperation is the merged read of the public settings, for a caller that
// has no identity. It is a READ that no gate decides.
func FragmentPublicReadOperation() rbac.Operation {
	return fragmentOperation(rbac.PermissionRead, "read_public_app_configs", errcode.Read)
}

// FragmentUpdateOperation is the update of one fragment.
func FragmentUpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: fragmentOperation(rbac.PermissionUpdate, "update_app_config_fragment", errcode.Update)}
}

// FragmentPartialBulkUpdateOperation is the partial bulk update.
func FragmentPartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: fragmentOperation(rbac.PermissionUpdate, "partial_bulk_update_app_config_fragments", errcode.Update)}
}

// FragmentPurgeOperation is the purge of one fragment.
func FragmentPurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: fragmentOperation(rbac.PermissionHardDelete, "purge_app_config_fragment", errcode.Purge)}
}

// FragmentPartialBulkPurgeOperation is the partial bulk purge.
func FragmentPartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: fragmentOperation(rbac.PermissionHardDelete, "partial_bulk_purge_app_config_fragments", errcode.Purge)}
}
