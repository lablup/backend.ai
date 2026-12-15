package containerregistry

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The types whose rule differs from the default.
const (
	typeGitlab    = "gitlab"
	typeGithub    = "github"
	typeECR       = "ecr"
	typeLocal     = "local"
	keyAPIEnd     = "api_endpoint"
	keyRegion     = "region"
	keyOwnerKind  = "owner_kind"
	ownerKindUser = "users"
	ownerKindOrg  = "orgs"
)

// keyRule is the settings keys of a type: the keys it allows and the keys it requires.
type keyRule struct {
	allowed  []string
	required []string
}

// serverRule returns the settings keys of a server of the type. Only gitlab (api_endpoint,
// required) and ecr (region, optional) have keys.
func serverRule(typ string) keyRule {
	switch typ {
	case typeGitlab:
		return keyRule{allowed: []string{keyAPIEnd}, required: []string{keyAPIEnd}}
	case typeECR:
		return keyRule{allowed: []string{keyRegion}}
	}
	return keyRule{}
}

// CheckServerSettings returns invalid input for settings of a server of the type that has a
// key the type does not know, lacks a key it requires, or has a value that is not a
// non-empty string.
func CheckServerSettings(op errcode.Operation, typ string, s entityext.Settings) error {
	return checkKeys(op, serverRule(typ), s)
}

// NamespaceRule is what a server type asks of its namespaces.
type NamespaceRule struct {
	// Empty is true for a type that has no namespace: the namespace is the empty string.
	Empty bool
	keys  keyRule
}

// NamespaceRuleOf returns the rule of the namespaces of a server of the type. local has no
// namespace and every other type needs a non-empty one. github needs the settings key
// `owner_kind`, users or orgs.
func NamespaceRuleOf(typ string) NamespaceRule {
	switch typ {
	case typeLocal:
		return NamespaceRule{Empty: true}
	case typeGithub:
		return NamespaceRule{keys: keyRule{allowed: []string{keyOwnerKind}, required: []string{keyOwnerKind}}}
	}
	return NamespaceRule{}
}

// CheckNamespace returns invalid input for a namespace the rule does not accept.
func (r NamespaceRule) CheckNamespace(op errcode.Operation, namespace string) error {
	switch {
	case r.Empty && namespace != "":
		return invalid(op, "a registry of this type has no namespace: the namespace must be empty")
	case !r.Empty && namespace == "":
		return invalid(op, "a registry of this type needs a namespace")
	}
	return nil
}

// CheckSettings returns invalid input for namespace settings the rule does not accept.
func (r NamespaceRule) CheckSettings(op errcode.Operation, s entityext.Settings) error {
	if err := checkKeys(op, r.keys, s); err != nil {
		return err
	}
	return r.checkOwnerKind(op, s)
}

func (r NamespaceRule) checkOwnerKind(op errcode.Operation, s entityext.Settings) error {
	if !slices.Contains(r.keys.allowed, keyOwnerKind) {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(s.JSON(), &m); err != nil {
		return invalid(op, "settings values must be strings")
	}
	if v := m[keyOwnerKind]; v != ownerKindUser && v != ownerKindOrg {
		return invalid(op, fmt.Sprintf("%s must be %s or %s", keyOwnerKind, ownerKindUser, ownerKindOrg))
	}
	return nil
}

func checkKeys(op errcode.Operation, r keyRule, s entityext.Settings) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(s.JSON(), &m); err != nil {
		return invalid(op, "settings is not an object")
	}
	for k, raw := range m {
		if !slices.Contains(r.allowed, k) {
			return invalid(op, fmt.Sprintf("settings key %q is not known to this registry type", k))
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil || v == "" {
			return invalid(op, fmt.Sprintf("settings key %q must be a non-empty string", k))
		}
	}
	for _, k := range r.required {
		if _, ok := m[k]; !ok {
			return invalid(op, fmt.Sprintf("settings key %q is required", k))
		}
	}
	return nil
}
